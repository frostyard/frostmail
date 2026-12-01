//go:build linux && integration

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/nsgo-dev/nsgo/base/toast"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestUndoSendShowsBehindThreeToasts checks the undo send toast's place in
// NSGo's queue: the 3 toasts the queue shows are full, and the undo send one
// shows at once all the same. NSGo fills the last places by priority and
// then age, so the undo send takes a slot of its own, even behind 3 earlier
// toasts of its own priority, and one already showing stays for the Outbox.
func TestUndoSendShowsBehindThreeToasts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		earlier func(a *nsgotest.App, sends *sendToasts, toaster *ui.Toaster, draft int64)
	}{
		{"normal toasts", func(_ *nsgotest.App, _ *sendToasts, toaster *ui.Toaster, _ int64) {
			for i := 1; i <= 3; i++ {
				toaster.Show(ui.ToastContent{Title: fmt.Sprintf("Earlier toast %d", i)})
			}
		}},
		{"high priority notifications", func(_ *nsgotest.App, _ *sendToasts, toaster *ui.Toaster, _ int64) {
			for i := 1; i <= 3; i++ {
				toaster.Show(ui.ToastContent{Title: fmt.Sprintf("Earlier notice %d", i), Type: ui.ToastInfo, Duration: -1, Priority: toast.PriorityHigh})
			}
		}},
		{"earlier undo sends", func(_ *nsgotest.App, sends *sendToasts, _ *ui.Toaster, draft int64) {
			for i := 1; i <= 3; i++ {
				at := time.Now().Add(10 * time.Second)
				notice, window := queuedToast(&api.OutboxItem{ID: int64(i), DraftID: &draft, Subject: fmt.Sprintf("Earlier send %d", i), SendAt: &at})
				sends.show(notice, window)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var toaster *ui.Toaster
			var sends *sendToasts
			a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				toaster = ui.NewToaster(cx)
				sends = &sendToasts{toaster: toaster, cx: cx}
				return ui.Toasts{Toaster: toaster}
			})
			sendAt := time.Now().Add(10 * time.Second)
			draft := int64(9)
			notice, window := queuedToast(&api.OutboxItem{ID: 9, DraftID: &draft, Subject: "A message to take back", SendAt: &sendAt})
			if notice.Action != "Undo send" || window <= 0 {
				t.Fatalf("the item offers %q for %v, want Undo send until its window ends", notice.Action, window)
			}
			a.Post(func() {
				tc.earlier(a, sends, toaster, draft)
				sends.show(notice, window)
			})
			a.Settle()
			if !a.Exists("label:Undo send") || !a.Exists("text:A message to take back") {
				t.Fatal("the undo send toast waits behind the toasts already showing")
			}
			if tc.name == "earlier undo sends" {
				for i := 1; i <= 3; i++ {
					if !a.Exists(fmt.Sprintf("text:Earlier send %d", i)) {
						t.Errorf("earlier send %d's undo toast left the queue instead of staying for the Outbox", i)
					}
				}
			}
		})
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
