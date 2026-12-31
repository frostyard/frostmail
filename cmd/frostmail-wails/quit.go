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
	// Only the main page has an acknowledgement deadline. Once it answers
	// that it received the request, its contact question can stay open.
	quitAckTimeout    = mainCloseTimeout
	eventMainQuitting = "frostmail:main-quitting"
)

// quitWait waits for the main window's contact decision and for compose
// windows to settle their drafts, including any edits queued behind a save.
type quitWait struct {
	id           int // identifies this Quit to the main page
	mu           sync.Mutex
	waiting      map[string]bool // windows that have not given a final answer
	failed       []string        // windows whose edits were not settled
	mainDeadline *time.Timer
	composeLeft  int
	composeDone  chan struct{}
	done         chan struct{}
	finished     bool
}

// newQuitWait waits for the named windows. With none it is done at once.
func newQuitWait(names []string) *quitWait {
	q := &quitWait{waiting: map[string]bool{}, composeDone: make(chan struct{}), done: make(chan struct{})}
	for _, name := range names {
		q.waiting[name] = true
		if name != mainWindow {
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

// requestMain asks the main page to acknowledge Quit. A later Quit after an
// acknowledgement starts a fresh deadline without asking compose again.
func (q *quitWait) requestMain(w application.Window) {
	q.mu.Lock()
	if q.finished || !q.waiting[mainWindow] || q.mainDeadline != nil {
		q.mu.Unlock()
		return
	}
	var deadline *time.Timer
	deadline = time.AfterFunc(quitAckTimeout, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.mainDeadline == deadline {
			q.answerLocked(mainWindow, true)
		}
	})
	q.mainDeadline = deadline
	q.mu.Unlock()
	w.EmitEvent(eventMainQuitting, q.id)
}

func (q *quitWait) stopMainDeadline() { // q.mu must be held
	if q.mainDeadline != nil {
		q.mainDeadline.Stop()
		q.mainDeadline = nil
	}
}

func (q *quitWait) acknowledge(name string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if name == mainWindow {
		q.stopMainDeadline()
	}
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
	if name == mainWindow {
		q.stopMainDeadline()
	} else {
		q.composeLeft--
		if q.composeLeft == 0 {
			close(q.composeDone)
		}
	}
	if !saved {
		q.failed = append(q.failed, name)
	}
	if len(q.waiting) == 0 {
		close(q.done)
	}
}

// result keeps the app open on a failed answer or a missing compose answer.
// A compose veto does not have to wait for the main window's contact answer.
func (q *quitWait) result(timeout <-chan time.Time) (quit bool, held []string) {
	select {
	case <-q.composeDone:
	case <-timeout:
	}
	q.mu.Lock()
	if q.composeLeft == 0 && len(q.failed) == 0 {
		q.mu.Unlock()
		<-q.done
		q.mu.Lock()
	}
	defer q.mu.Unlock()
	q.finished = true
	q.stopMainDeadline()
	var mainKept bool
	for _, name := range q.failed {
		if name == mainWindow {
			mainKept = true
		} else {
			held = append(held, name)
		}
	}
	var silent []string
	for name := range q.waiting {
		if name != mainWindow {
			silent = append(silent, name)
		}
	}
	slices.Sort(silent)
	held = append(held, silent...)
	if mainKept {
		held = append(held, mainWindow)
	}
	return len(held) == 0, held
}

// quitWindows names the open windows whose pages take part in Quit.
// h.mu must be held.
func (h *host) quitWindows() []string {
	var names []string
	for name := range h.open {
		if (name == mainWindow && h.mainCloseWatching.Load()) || strings.HasPrefix(name, "compose-") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// quit handles Quit from the tray or Ctrl+Q. Unlike Close to tray, it can
// end the app when the main page becomes unresponsive.
func (h *host) quit() {
	h.mu.Lock()
	main := h.open[mainWindow]
	if q := h.quitting; q != nil {
		h.mu.Unlock()
		if main != nil {
			q.requestMain(main)
		}
		return
	}
	names := h.quitWindows()
	q := newQuitWait(names)
	h.quitID++
	q.id = h.quitID
	h.quitting = q
	var composers []application.Window
	for _, name := range names {
		if name != mainWindow {
			composers = append(composers, h.open[name])
		}
	}
	h.mu.Unlock()
	if main != nil {
		q.requestMain(main)
	}
	for _, w := range composers {
		w.EmitEvent(eventQuitting)
	}
	go func() {
		timer := time.NewTimer(quitTimeout)
		defer timer.Stop()
		ok, held := q.result(timer.C)
		h.mu.Lock()
		h.quitting = nil
		h.mu.Unlock()
		if ok {
			h.stopped.Store(true)
			h.app.Quit()
			return
		}
		h.app.Logger.Warn("not quitting: edits are not settled", "windows", held)
		if w, ok := h.window(held[0]); ok {
			raise(w)
		}
	}()
}

// mainQuitState accepts the main page's acknowledgement or decision only
// for the Quit that asked for it.
func (h *host) mainQuitState(id int, state string) {
	h.mu.Lock()
	q := h.quitting
	h.mu.Unlock()
	if q == nil || q.id != id {
		return
	}
	switch state {
	case "ack":
		q.acknowledge(mainWindow)
	case "keep", "finish":
		q.answer(mainWindow, state == "finish")
	}
}

// quitSaved is a compose window's final answer to a Quit.
func (h *host) quitSaved(name string, saved bool) {
	h.mu.Lock()
	q := h.quitting
	h.mu.Unlock()
	if q != nil && strings.HasPrefix(name, "compose-") {
		q.answer(name, saved)
	}
}
