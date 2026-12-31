package main

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// quitTimeout is how long Quit waits for the windows' answers. A save can
// take seconds; a window that says nothing for this long keeps the app open.
const quitTimeout = 30 * time.Second

// quitWait is one Quit that waits for the windows to say whether their
// edits are safe. A compose window saves a moment after the last key, behind
// any save still in flight, so a Quit that only waited a fixed time could end
// the app before the newest edit was sent. The main window answers for its
// contact editor. The app quits only when every window answered that its
// edits are saved or deliberately discarded.
type quitWait struct {
	mu      sync.Mutex
	waiting map[string]bool // the windows that have not answered
	failed  []string        // the windows whose edits were not settled
	done    chan struct{}   // closed when no window is waited for
}

// newQuitWait waits for the named windows. With none it is done at once.
func newQuitWait(names []string) *quitWait {
	q := &quitWait{waiting: map[string]bool{}, done: make(chan struct{})}
	for _, name := range names {
		q.waiting[name] = true
	}
	if len(q.waiting) == 0 {
		close(q.done)
	}
	return q
}

// answer records a window's answer: its edits are settled, or not. A window
// that is not waited for, or answers twice, changes nothing.
func (q *quitWait) answer(name string, saved bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.waiting[name] {
		return
	}
	delete(q.waiting, name)
	if !saved {
		q.failed = append(q.failed, name)
	}
	if len(q.waiting) == 0 {
		close(q.done)
	}
}

// result waits for every answer, or for timeout, and reports whether the
// app may quit. When it may not, held names the windows that keep it open:
// those whose edits were not settled, then those that did not answer, each in
// order.
func (q *quitWait) result(timeout <-chan time.Time) (quit bool, held []string) {
	select {
	case <-q.done:
	case <-timeout:
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	held = slices.Clone(q.failed)
	silent := make([]string, 0, len(q.waiting))
	for name := range q.waiting {
		silent = append(silent, name)
	}
	slices.Sort(silent)
	held = append(held, silent...)
	return len(held) == 0, held
}

// quitWindows names the open windows whose pages take part in Quit: a main
// window whose page registered its close handler, for its contact editor, and
// every compose window for its draft.
func (h *host) quitWindows() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var names []string
	for name := range h.open {
		if (name == mainWindow && h.mainCloseWatching.Load()) || strings.HasPrefix(name, "compose-") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// quit ends the app from the tray or Ctrl+Q, once every participating window
// has answered (quitWait). A window whose save failed or whose contact edit
// was kept, or that does not answer in quitTimeout, keeps the app open and
// comes forward. A responsive editor shows the error and asks before losing
// edits on close. An unresponsive editor can still be closed from the desktop.
func (h *host) quit() {
	q := newQuitWait(h.quitWindows())
	h.mu.Lock()
	if h.quitting != nil {
		h.mu.Unlock()
		return
	}
	h.quitting = q
	windows := make(map[string]interface{ EmitEvent(string, ...any) bool }, len(q.waiting))
	for name := range q.waiting {
		if w, ok := h.open[name]; ok {
			windows[name] = w
		}
	}
	h.mu.Unlock()
	for _, w := range windows {
		w.EmitEvent(eventQuitting)
	}
	go func() {
		ok, held := q.result(time.After(quitTimeout))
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

// quitSaved is a window's answer to a Quit.
func (h *host) quitSaved(name string, saved bool) {
	h.mu.Lock()
	q := h.quitting
	h.mu.Unlock()
	if q != nil {
		q.answer(name, saved)
	}
}
