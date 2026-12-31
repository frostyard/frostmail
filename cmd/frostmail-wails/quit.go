package main

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// quitAckTimeout is how long Quit waits for a page to acknowledge its
// request. Acknowledgement comes before saving or prompting, so neither is
// bounded by this deadline.
const quitAckTimeout = composeCloseTimeout

// quitWait is one Quit that waits for the windows to say whether their
// edits are safe. A compose window saves a moment after the last key, behind
// any save still in flight, so a Quit that only waited a fixed time could end
// the app before the newest edit was sent. The main window answers for its
// contact editor. A page that never acknowledges does not hold Quit; once a
// page acknowledges, its final answer has no deadline.
type quitWait struct {
	mu           sync.Mutex
	waiting      map[string]bool // the windows that have not given a final answer
	acknowledged map[string]bool // the waiting windows whose pages acknowledged Quit
	failed       []string        // the windows whose edits were not settled
	done         chan struct{}   // closed when no window is waited for
}

// newQuitWait waits for the named windows. With none it is done at once.
func newQuitWait(names []string) *quitWait {
	q := &quitWait{waiting: map[string]bool{}, acknowledged: map[string]bool{}, done: make(chan struct{})}
	for _, name := range names {
		q.waiting[name] = true
	}
	if len(q.waiting) == 0 {
		close(q.done)
	}
	return q
}

// acknowledge records that a window's page received Quit and started handling
// it. Its save or question may now take as long as it needs.
func (q *quitWait) acknowledge(name string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.waiting[name] {
		q.acknowledged[name] = true
	}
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
	delete(q.acknowledged, name)
	if !saved {
		q.failed = append(q.failed, name)
	}
	if len(q.waiting) == 0 {
		close(q.done)
	}
}

// result waits for every acknowledged window's final answer. At the
// acknowledgement deadline it stops waiting for silent pages, then reports
// whether the app may quit. When it may not, held names the windows whose
// edits were not settled, in answer order.
func (q *quitWait) result(timeout <-chan time.Time) (quit bool, held []string) {
	select {
	case <-q.done:
	case <-timeout:
		q.mu.Lock()
		for name := range q.waiting {
			if !q.acknowledged[name] {
				delete(q.waiting, name)
			}
		}
		waiting := len(q.waiting) != 0
		q.mu.Unlock()
		if waiting {
			<-q.done
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	held = slices.Clone(q.failed)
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

// quit ends the app from the tray or Ctrl+Q. A page that does not acknowledge
// within quitAckTimeout does not hold it. Every acknowledged window must give
// its final answer, however long its save or question takes; a failed save or
// a contact edit that was kept then keeps the app open and comes forward.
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
		ok, held := q.result(time.After(quitAckTimeout))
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

// quitAcknowledged records that a window's page started handling Quit.
func (h *host) quitAcknowledged(name string) {
	h.mu.Lock()
	q := h.quitting
	h.mu.Unlock()
	if q != nil {
		q.acknowledge(name)
	}
}

// quitSaved is a window's final answer to a Quit.
func (h *host) quitSaved(name string, saved bool) {
	h.mu.Lock()
	q := h.quitting
	h.mu.Unlock()
	if q != nil {
		q.answer(name, saved)
	}
}
