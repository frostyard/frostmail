package main

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/frostyard/frostmail/internal/config"
)

// The main window is kept on the device: its size, and whether it is
// maximized. A start shows the window as it was left. It is the device's,
// as app.json is, and lives beside it, not in maild. Its place on the
// screen is the desktop's to choose: a Wayland compositor tells no window
// where it is and takes no place from one. The panes' widths and how the
// list is shown are the page's (frontend/src/data/stores.ts).

// windowState is the main window as the device keeps it. Width and Height
// are of the window when it is not maximized.
type windowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitzero"`
}

// The first size of the main window, and the least: a kept size under the
// least is not used, and the window does not go under it.
const (
	mainWidth, mainHeight       = 1200, 780
	mainMinWidth, mainMinHeight = 800, 500
	// maxKept bounds a kept size: no screen is larger, and a file that
	// says otherwise is not the app's.
	maxKept = 16384
	// keepAfter is how long the window's size rests before it is written:
	// a drag of the border changes it many times a second.
	keepAfter = 400 * time.Millisecond
)

// size is the size the window opens at: the kept one, or the first size
// where the kept one is missing or out of bounds.
func (s windowState) size() (width, height int) {
	if s.Width < mainMinWidth || s.Height < mainMinHeight || s.Width > maxKept || s.Height > maxKept {
		return mainWidth, mainHeight
	}
	return s.Width, s.Height
}

// windowStateFile is where the main window's state is kept: window.json
// beside app.json.
func windowStateFile(getenv func(string) string) (string, error) {
	app, err := config.AppConfigFile(getenv)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(app), "window.json"), nil
}

// readWindowState reads the kept state. A missing or unreadable file is no
// kept state: the window opens at its first size.
func readWindowState(path string) windowState {
	var s windowState
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return windowState{}
	}
	return s
}

// writeWindowState writes the state at path atomically, readable by the
// user only.
func writeWindowState(path string, s windowState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".window-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// windowKeeper keeps the main window's state as the window changes: it
// takes each observation and writes the last one once the window rests.
type windowKeeper struct {
	path string

	mu    sync.Mutex
	state windowState
	timer *time.Timer
	warn  func(error)
}

// newWindowKeeper starts from what the device keeps at path.
func newWindowKeeper(path string, warn func(error)) *windowKeeper {
	return &windowKeeper{path: path, state: readWindowState(path), warn: warn}
}

// kept is the state as last observed, or as read at the start.
func (k *windowKeeper) kept() windowState {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state
}

// observe takes the window as it is now. A maximized window keeps the size
// it had before: the size it returns to. A size under the least is the
// window's while it is hidden or not yet laid out, and is not kept.
func (k *windowKeeper) observe(width, height int, maximised bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	next := k.state
	next.Maximised = maximised
	if !maximised && width >= mainMinWidth && height >= mainMinHeight && width <= maxKept && height <= maxKept {
		next.Width, next.Height = width, height
	}
	if next == k.state {
		return
	}
	k.state = next
	if k.timer != nil {
		k.timer.Stop()
	}
	k.timer = time.AfterFunc(keepAfter, k.flush)
}

// flush writes the state now: when the window rests, and when it closes.
func (k *windowKeeper) flush() {
	k.mu.Lock()
	if k.timer != nil {
		k.timer.Stop()
		k.timer = nil
	}
	state := k.state
	k.mu.Unlock()
	if state == (windowState{}) || state == readWindowState(k.path) {
		return
	}
	if err := writeWindowState(k.path, state); err != nil && k.warn != nil {
		k.warn(err)
	}
}
