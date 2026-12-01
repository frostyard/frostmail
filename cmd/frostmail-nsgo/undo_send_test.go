//go:build linux && integration

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestUndoSendShowsBehindThreeToasts checks the undo send toast's place in
// NSGo's queue: 3 earlier toasts fill the 3 it shows, and the undo send one
// shows at once all the same, as its priority puts it first. Without the
// priority it is the 4th toast, and it waits until one of the 3 ends.
func TestUndoSendShowsBehindThreeToasts(t *testing.T) {
	var toaster *ui.Toaster
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		toaster = ui.NewToaster(cx)
		return ui.Toasts{Toaster: toaster}
	})
	sendAt := time.Now().Add(10 * time.Second)
	draft := int64(3)
	notice, window := queuedToast(&api.OutboxItem{ID: 7, DraftID: &draft, Subject: "A message to take back", SendAt: &sendAt})
	if notice.Action != "Undo send" || window <= 0 {
		t.Fatalf("the item offers %q for %v, want Undo send until its window ends", notice.Action, window)
	}
	a.Post(func() {
		for i := 1; i <= 3; i++ {
			toaster.Show(ui.ToastContent{Title: fmt.Sprintf("Earlier toast %d", i)})
		}
		toaster.Show(notice)
	})
	a.Settle()
	if !a.Exists("label:Undo send") {
		t.Fatal("the undo send toast waits behind 3 earlier toasts")
	}
}

// TestUndoSendEndsWithItsWindowInTheBackground checks the end of the undo
// window: the toast closes when maild sends, even if the app spent the
// window in the background, where NSGo's toasts pause their timeouts. A
// toast that outlives the window offers a take-back that cannot happen.
func TestUndoSendEndsWithItsWindowInTheBackground(t *testing.T) {
	a := fixtureWorkspace(t)
	a.WaitFor("label:Your trip to Lisbon: itinerary", 8*time.Second)
	a.Press("label:Compose")
	a.WaitFor("label:Subject", 5*time.Second)
	a.Type("label:To", "fixture@example.test")
	a.Type("label:Subject", "A message to take back")
	a.Press("label:Send")
	a.WaitFor("label:Undo send", 5*time.Second)
	a.SetEnvironment(core.Environment{OS: "linux", Idiom: core.IdiomDesktop, PixelRatio: 1, Lifecycle: core.LifecycleBackground})
	a.FastForward(20 * time.Second)
	// A target's frames leave a dismissed toast in the tree until its exit
	// runs, and only the clock moves that: 200 ms, as NSGo's motion is.
	a.Advance(2 * time.Second)
	a.WaitForGone("label:Undo send", 5*time.Second)
}
