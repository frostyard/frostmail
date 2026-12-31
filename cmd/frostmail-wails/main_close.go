package main

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventMainClose      = "frostmail:main-close"
	eventMainCloseState = "frostmail:main-close-state"
	mainCloseTimeout    = composeCloseTimeout
)

type mainCloseRequest struct {
	ID int `json:"id"`
}

// watchMainClose gives the main window's page the first chance to protect a
// contact edit before the desktop closes the window. The page acknowledges a
// request before asking its question, so a responsive dialog is not timed out.
// If the page never acknowledges, the native window closes as usual with
// tray closing off. A later Close starts a new acknowledgement deadline even
// while an earlier question is open. pending lets the window hook distinguish
// that forced close from Close to tray.
func (h *host) watchMainClose(w application.Window, pending *atomic.Bool) func(*application.WindowEvent) {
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
	off := h.app.Event.On(eventMainCloseState, func(e *application.CustomEvent) {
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
			h.mainCloseWatching.Store(true)
		case "unwatch":
			watching = false
			h.mainCloseWatching.Store(false)
			pending.Store(false)
			stopWaiting()
		case "keep":
			// Keep editing leaves the window and its draft untouched. The
			// next Close is a new request and asks again.
			pending.Store(false)
			stopWaiting()
		case "finish":
			closing = true
			h.mainCloseWatching.Store(false)
			stopWaiting()
			// Finish is an approved close, not a request to hide to tray.
			pending.Store(true)
			mu.Unlock()
			w.Close()
			return
		default:
			// Wails decodes the page's numeric acknowledgement as float64.
			if ack, ok := e.Data.(float64); ok && ack == float64(requestID) {
				// The page is responsive. Keep pending set until it answers
				// keep or finish; a later Close starts a new deadline.
				stopWaiting()
			}
		}
		mu.Unlock()
	})
	return func(e *application.WindowEvent) {
		mu.Lock()
		if !watching || closing {
			closing = true
			h.mainCloseWatching.Store(false)
			stopWaiting()
			mu.Unlock()
			off()
			return
		}
		e.Cancel()
		if deadline != nil {
			mu.Unlock()
			return // already waiting for this request's acknowledgement
		}
		pending.Store(true)
		requestID++
		id := requestID
		deadline = time.AfterFunc(mainCloseTimeout, func() {
			mu.Lock()
			if deadline == nil || requestID != id || closing {
				mu.Unlock()
				return
			}
			closing = true
			h.mainCloseWatching.Store(false)
			deadline = nil
			mu.Unlock()
			h.app.Logger.Warn("closing an unresponsive main window", "window", w.Name())
			w.Close()
		})
		mu.Unlock()
		w.EmitEvent(eventMainClose, mainCloseRequest{ID: id})
	}
}
