package main

import (
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventComposeClose      = "frostmail:compose-close"
	eventComposeCloseState = "frostmail:compose-close-state"
	composeCloseTimeout    = 3 * time.Second
)

type composeCloseRequest struct {
	DraftID int64 `json:"draftId"`
	ID      int   `json:"id"`
}

// watchComposeClose gives the editor the first chance to handle the desktop's
// Close (Alt+F4 or the compositor's menu). A responsive page acknowledges the
// request before saving or prompting, so slow saves and dialogs aren't timed
// out. If the page never acknowledges, let the native window close as usual.
func (h *host) watchComposeClose(w application.Window, draft int64) func(*application.WindowEvent) {
	var mu sync.Mutex
	var watching, closing bool
	var requestID int
	var deadline *time.Timer
	stopWaiting := func() { // mu must be held
		if deadline != nil {
			deadline.Stop()
			deadline = nil
		}
	}
	off := h.app.Event.On(eventComposeCloseState, func(e *application.CustomEvent) {
		if e.Sender != w.Name() {
			return
		}
		mu.Lock()
		if closing {
			mu.Unlock()
			return
		}
		state, _ := e.Data.(string)
		switch state {
		case "watch":
			watching = true
		case "unwatch":
			watching = false
		case "finish":
			closing = true
			stopWaiting()
			mu.Unlock()
			w.Close()
			return
		default:
			// Wails decodes the editor's numeric acknowledgement as float64.
			if ack, ok := e.Data.(float64); ok && ack == float64(requestID) {
				stopWaiting()
			}
		}
		mu.Unlock()
	})
	return func(e *application.WindowEvent) {
		mu.Lock()
		if !watching || closing {
			closing = true
			stopWaiting()
			mu.Unlock()
			off()
			return
		}
		e.Cancel()
		if deadline != nil {
			mu.Unlock()
			return // already waiting; repeated closes don't reset the deadline
		}
		requestID++
		id := requestID
		deadline = time.AfterFunc(composeCloseTimeout, func() {
			mu.Lock()
			if deadline == nil || requestID != id {
				mu.Unlock()
				return
			}
			closing = true
			deadline = nil
			mu.Unlock()
			h.app.Logger.Warn("closing an unresponsive compose window", "window", w.Name())
			w.Close()
		})
		mu.Unlock()
		w.EmitEvent(eventComposeClose, composeCloseRequest{DraftID: draft, ID: id})
	}
}
