package main

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// A silent compose window vetoes Quit; it may hold the only copy of a draft.
	quitTimeout = 30 * time.Second
	// Main and event pages acknowledge before asking about edits. A question
	// on a responsive page can stay open past the acknowledgement deadline.
	quitAckTimeout     = mainCloseTimeout
	eventMainQuitting  = "frostmail:main-quitting"
	eventEventQuitting = "frostmail:event-quitting"
)

// quitWait waits for main and event page decisions and for compose windows
// to settle their drafts, including any edits queued behind a save.
type quitWait struct {
	id          int // identifies this Quit to the main and event pages
	mu          sync.Mutex
	waiting     map[string]bool // windows that have not given a final answer
	failed      []string        // windows whose edits were not settled
	deadlines   map[string]*time.Timer
	composeLeft int
	composeDone chan struct{}
	vetoed      chan struct{}
	done        chan struct{}
	finished    bool
}

func isCompose(name string) bool { return strings.HasPrefix(name, "compose-") }

// newQuitWait waits for the named windows. With none it is done at once.
func newQuitWait(names []string) *quitWait {
	q := &quitWait{
		waiting: map[string]bool{}, deadlines: map[string]*time.Timer{},
		composeDone: make(chan struct{}), vetoed: make(chan struct{}), done: make(chan struct{}),
	}
	for _, name := range names {
		q.waiting[name] = true
		if isCompose(name) {
			q.composeLeft++
		}
	}
	if q.composeLeft == 0 {
		close(q.composeDone)
	}
	if len(q.waiting) == 0 {
		close(q.done)
	}
	return q
}

// requestPage asks the main page or an event page to acknowledge Quit. A later Quit
// starts a fresh deadline for pages that acknowledged but haven't decided.
func (q *quitWait) requestPage(name string, w application.Window) {
	q.mu.Lock()
	if q.finished || !q.waiting[name] || q.deadlines[name] != nil {
		q.mu.Unlock()
		return
	}
	var deadline *time.Timer
	deadline = time.AfterFunc(quitAckTimeout, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.deadlines[name] == deadline {
			q.answerLocked(name, true)
		}
	})
	q.deadlines[name] = deadline
	q.mu.Unlock()
	if name == mainWindow {
		w.EmitEvent(eventMainQuitting, q.id)
	} else {
		w.DispatchWailsEvent(&application.CustomEvent{Name: eventEventQuitting, Data: q.id, Sender: name})
	}
}

func (q *quitWait) stopDeadline(name string) { // q.mu must be held
	if deadline := q.deadlines[name]; deadline != nil {
		deadline.Stop()
		delete(q.deadlines, name)
	}
}

func (q *quitWait) acknowledge(name string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.stopDeadline(name)
	return !q.finished && q.waiting[name]
}

// answer records whether a window's edits are settled. An unwaited window
// or a second answer changes nothing.
func (q *quitWait) answer(name string, saved bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.answerLocked(name, saved)
}

func (q *quitWait) answerLocked(name string, saved bool) {
	if q.finished || !q.waiting[name] {
		return
	}
	delete(q.waiting, name)
	q.stopDeadline(name)
	if isCompose(name) {
		q.composeLeft--
		if q.composeLeft == 0 {
			close(q.composeDone)
		}
	}
	if !saved {
		if len(q.failed) == 0 {
			close(q.vetoed)
		}
		q.failed = append(q.failed, name)
	}
	if len(q.waiting) == 0 {
		close(q.done)
	}
}

// result keeps the app open on a veto or a missing compose answer. If Quit
// is already blocked, it need not wait for the remaining editor questions.
func (q *quitWait) result(timeout <-chan time.Time) (quit bool, held []string) {
	select {
	case <-q.composeDone:
	case <-timeout:
	}
	q.mu.Lock()
	if q.composeLeft == 0 && len(q.failed) == 0 {
		q.mu.Unlock()
		select {
		case <-q.done:
		case <-q.vetoed:
		}
		q.mu.Lock()
	}
	defer q.mu.Unlock()
	q.finished = true
	for name := range q.deadlines {
		q.stopDeadline(name)
	}
	var mainKept bool
	var eventKept []string
	for _, name := range q.failed {
		switch {
		case name == mainWindow:
			mainKept = true
		case isCompose(name):
			held = append(held, name)
		default:
			eventKept = append(eventKept, name)
		}
	}
	var silent []string
	for name := range q.waiting {
		if isCompose(name) {
			silent = append(silent, name)
		}
	}
	slices.Sort(silent)
	held = append(held, silent...)
	if mainKept {
		held = append(held, mainWindow)
	}
	held = append(held, eventKept...)
	return len(held) == 0, held
}

// quitWindows names the open windows whose pages take part in Quit.
// h.mu must be held.
func (h *host) quitWindows() []string {
	var names []string
	for name := range h.open {
		if (name == mainWindow && h.mainCloseWatching.Load()) || isCompose(name) || eventLabel(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// quitSnapshot records the recipients and the main window under h.mu.
// A repeated Quit can renew the main deadline even after it unwatched.
func (h *host) quitSnapshot(names []string) map[string]application.Window {
	windows := make(map[string]application.Window, len(names)+1)
	windows[mainWindow] = h.open[mainWindow]
	for _, name := range names {
		windows[name] = h.open[name]
	}
	return windows
}

func requestQuit(q *quitWait, names []string, windows map[string]application.Window, first bool) {
	if main := windows[mainWindow]; main != nil {
		q.requestPage(mainWindow, main)
	}
	for _, name := range names {
		if isCompose(name) {
			if first {
				windows[name].EmitEvent(eventQuitting)
			}
		} else if name != mainWindow {
			q.requestPage(name, windows[name])
		}
	}
}

// quit handles Quit from the tray or Ctrl+Q. Unlike Close to tray, it can
// end the app when the main or an event page becomes unresponsive.
func (h *host) quit() {
	h.mu.Lock()
	if h.stopped.Load() {
		h.mu.Unlock()
		return
	}
	names := h.quitWindows()
	windows := h.quitSnapshot(names)
	q := h.quitting
	if q != nil {
		h.mu.Unlock()
		requestQuit(q, names, windows, false)
		return
	}

	events := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !eventLabel(name) })
	eventsFirst := len(events) > 0
	if eventsFirst {
		names = events
	}
	q = newQuitWait(names)
	h.quitID++
	q.id = h.quitID
	h.quitting = q
	h.mu.Unlock()
	requestQuit(q, names, windows, true)
	go func() {
		ok := true
		var held []string
		if eventsFirst {
			ok, held = q.result(nil)
			if ok {
				// Do not take a main page or compose answer before an event
				// question that can be left open while those editors change.
				h.mu.Lock()
				names := slices.DeleteFunc(h.quitWindows(), eventLabel)
				current := h.quitSnapshot(names)
				next := newQuitWait(names)
				next.id = q.id
				h.quitting = next
				h.mu.Unlock()
				requestQuit(next, names, current, true)
				q = next
			}
		}
		if ok {
			timer := time.NewTimer(quitTimeout)
			defer timer.Stop()
			ok, held = q.result(timer.C)
		}
		h.mu.Lock()
		if ok {
			// While an editor was answering, another event could have opened
			// (or reused a closed window's name). It was not asked to close.
			for name, w := range h.open {
				if eventLabel(name) && windows[name] != w {
					held = append(held, name)
				}
			}
			slices.Sort(held)
			ok = len(held) == 0
		}
		h.quitting = nil
		stop := ok && !h.stopped.Swap(true)
		h.mu.Unlock()
		if ok {
			if stop {
				h.app.Quit()
			}
			return
		}
		h.app.Logger.Warn("not quitting: edits are not settled", "windows", held)
		if w, ok := h.window(held[0]); ok {
			raise(w)
		}
	}()
}

// pageQuitState accepts the caller's acknowledgement or decision only for
// the Quit that asked for it.
func (h *host) pageQuitState(name string, id int, state string) {
	h.mu.Lock()
	q := h.quitting
	h.mu.Unlock()
	if q == nil || q.id != id {
		return
	}
	switch state {
	case "ack":
		q.acknowledge(name)
	case "ask":
		if q.acknowledge(name) {
			if w, ok := h.window(name); ok {
				raise(w)
			}
		}
	case "keep", "finish":
		q.answer(name, state == "finish")
	}
}

// quitSaved is a compose window's final answer to a Quit.
func (h *host) quitSaved(name string, saved bool) {
	h.mu.Lock()
	q := h.quitting
	h.mu.Unlock()
	if q != nil && isCompose(name) {
		q.answer(name, saved)
	}
}
