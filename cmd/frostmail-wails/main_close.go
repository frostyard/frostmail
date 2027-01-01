package main

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	eventMainClose       = "frostmail:main-close"
	eventMainCloseState  = "frostmail:main-close-state"
	eventEventClose      = "frostmail:event-close"
	eventEventCloseState = "frostmail:event-close-state"
	mainCloseTimeout     = composeCloseTimeout
)

type pageCloseRequest struct {
	ID int `json:"id"`
}

// watchPageClose gives the main and event pages a chance to protect edits
// before a native close. An acknowledged request can wait for the user's
// decision; a later Close starts a new acknowledgement deadline. pending
// also tells the main window not to hide an approved or forced close.
func (h *host) watchPageClose(w application.Window, pending *atomic.Bool) func(*application.WindowEvent) {
	isMain := w.Name() == mainWindow
	stateEvent := eventEventCloseState
	unresponsive := "closing an unresponsive event window"
	if isMain {
		stateEvent = eventMainCloseState
		unresponsive = "closing an unresponsive main window"
	}
	setMainWatching := func(watching bool) {
		if isMain {
			h.mainCloseWatching.Store(watching)
		}
	}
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
	off := h.app.Event.On(stateEvent, func(e *application.CustomEvent) {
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
			setMainWatching(true)
		case "unwatch":
			watching = false
			setMainWatching(false)
			pending.Store(false)
			stopWaiting()
		case "keep":
			// Keep editing leaves the window and its draft untouched. The
			// next Close is a new request and asks again.
			pending.Store(false)
			stopWaiting()
		case "finish":
			closing = true
			setMainWatching(false)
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
			setMainWatching(false)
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
			setMainWatching(false)
			deadline = nil
			mu.Unlock()
			h.app.Logger.Warn(unresponsive, "window", w.Name())
			w.Close()
		})
		mu.Unlock()
		request := pageCloseRequest{ID: id}
		if isMain {
			w.EmitEvent(eventMainClose, request)
		} else {
			// EmitEvent broadcasts, so it could ask the wrong event editor.
			w.DispatchWailsEvent(&application.CustomEvent{Name: eventEventClose, Data: request, Sender: w.Name()})
		}
	}
}
