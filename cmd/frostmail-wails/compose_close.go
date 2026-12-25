package main

import (
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventComposeClose      = "frostmail:compose-close"
	eventComposeCloseState = "frostmail:compose-close-state"
)

// watchComposeClose gives the editor the first chance to handle the desktop's
// Close (Alt+F4 or the compositor's menu). The page only guards its own
// window and only while the editor is listening. Once the editor has saved,
// discarded or sent the draft it asks to close without another round trip.
func (h *host) watchComposeClose(w application.Window, draft int64) func(*application.WindowEvent) {
	var watching atomic.Bool
	off := h.app.Event.On(eventComposeCloseState, func(e *application.CustomEvent) {
		if e.Sender != w.Name() {
			return
		}
		switch state, _ := e.Data.(string); state {
		case "watch":
			watching.Store(true)
		case "unwatch":
			watching.Store(false)
		case "finish":
			watching.Store(false)
			w.Close()
		}
	})
	return func(e *application.WindowEvent) {
		if watching.Load() {
			e.Cancel()
			w.EmitEvent(eventComposeClose, draft)
			return
		}
		off()
	}
}
