package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/icons"
	"github.com/frostyard/frostmail/internal/desktop/settings"
)

// The app's windows, by name. Compose and event windows add what they show
// (compose-<draft>, event-<id>).
const (
	mainWindow      = "main"
	settingsWindow  = "settings"
	remindersWindow = "reminders"
	activityWindow  = "activity"
)

// The events the shell sends a window's page (frontend/src/shell).
const (
	eventOpenMessage  = "open-message"
	eventSettingsPane = "settings-pane"
	eventFilesDropped = "frostmail:files-dropped"
	eventCommand      = "frostmail:command"
	eventChrome       = "frostmail:chrome"
	eventQuitting     = "frostmail:quitting"
)

// showAfter is how long a window stays hidden waiting for its page's first
// frame: the page shows its own window once it has rendered, so the first
// frame is never WebKit's blank page; after this the window shows anyway.
const showAfter = 1500 * time.Millisecond

// role is what a window's page learns of itself from its URL
// (frontend/src/shell/role.ts): which draft, event or pane it shows, and the
// key of the maild that owns it, so the window compares every connection
// with it and closes when a later one reaches another maild
// (docs/specs/settings-ui.md, Server pane).
type role struct {
	Compose   *int64          `json:"compose,omitzero"`
	Fresh     bool            `json:"fresh,omitzero"`
	Event     json.RawMessage `json:"event,omitzero"`
	Settings  bool            `json:"settings,omitzero"`
	Pane      string          `json:"pane,omitzero"`
	Reminders bool            `json:"reminders,omitzero"`
	Activity  bool            `json:"activity,omitzero"`
	Maild     *string         `json:"maild,omitzero"`
}

// url is the app's page with the role in its query, as one JSON value: the
// page reads it before it renders. A lodge address in the maild key is only
// ever a query value here, never script.
func (r role) url() (string, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	if string(b) == "{}" {
		return "/", nil
	}
	return "/?role=" + url.QueryEscape(string(b)), nil
}

// spec is one window to open.
type spec struct {
	name, title   string
	width, height int
	minW, minH    int
	onTop         bool
	fileDrop      bool
	role          role
	// keeper, for the main window, keeps its size and whether it is
	// maximized between runs (windowstate.go).
	keeper *windowKeeper
}

// window returns an open window by name.
func (h *host) window(name string) (application.Window, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w, ok := h.open[name]
	return w, ok
}

// raise brings an open window forward.
func raise(w application.Window) {
	w.UnMinimise()
	w.Show()
	w.Focus()
}

// openWindow opens a window of the app, or raises the one that has the
// name. Every window draws its own title bar (docs/specs/ui.md, Layout), so
// none has the desktop's; each loads only the app, starts hidden and shows
// with its first frame.
func (h *host) openWindow(s spec) (application.Window, error) {
	if w, ok := h.window(s.name); ok {
		raise(w)
		return w, nil
	}
	page, err := s.role.url()
	if err != nil {
		return nil, err
	}
	dark := h.app.Env.IsDarkMode()
	background := application.NewRGB(246, 246, 246)
	if dark {
		background = application.NewRGB(30, 30, 30)
	}
	start := application.WindowStateNormal
	if s.keeper != nil && s.keeper.kept().Maximised {
		start = application.WindowStateMaximised
	}
	// No window opens larger than the screen it opens on.
	width, height := h.fitScreen(s.width, s.height)
	w := h.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             s.name,
		StartState:       start,
		Title:            s.title,
		Width:            width,
		Height:           height,
		MinWidth:         s.minW,
		MinHeight:        s.minH,
		AlwaysOnTop:      s.onTop,
		URL:              page,
		Frameless:        true,
		Hidden:           true,
		BackgroundColour: background,
		EnableFileDrop:   s.fileDrop,
		DevToolsEnabled:  h.getenv("FROSTMAIL_DEVTOOLS") == "1",
		Linux:            application.LinuxWindow{Icon: icons.Tray()},
	})
	h.mu.Lock()
	h.open[s.name] = w
	if s.role.Compose != nil {
		h.composeIDs[s.name] = *s.role.Compose
	}
	h.mu.Unlock()

	// The native side of a window (native_linux.go) is set before its first
	// page commits: the navigation policy, spelling, the title and the
	// client-side frame.
	prepared := false
	w.RegisterHook(events.Linux.WindowLoadStarted, func(*application.WindowEvent) {
		if prepared {
			return
		}
		prepared = true
		h.prepareWindow(w, s.title)
	})
	// On Windows the native side follows the window's web view, which
	// Wails makes when the window runs and again after its process fails
	// (native_windows.go).
	h.watchWindow(w, s.title)
	if s.name == mainWindow {
		// A window's taskbar button is made when it shows, and a new one
		// has no count: the main window's gets the count again each time.
		w.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
			h.taskbarCount(h.unread.Load())
		})
	}
	w.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		if files := e.Context().DroppedFiles(); len(files) > 0 {
			w.EmitEvent(eventFilesDropped, files)
		}
	})
	if k := s.keeper; k != nil {
		observe := func(*application.WindowEvent) {
			width, height := h.windowSize(w)
			k.observe(width, height, w.IsMaximised())
		}
		for _, event := range []events.WindowEventType{
			events.Linux.WindowDidResize, events.Common.WindowDidResize,
			events.Common.WindowMaximise, events.Common.WindowUnMaximise,
		} {
			w.OnWindowEvent(event, observe)
		}
	}
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if e.IsCancelled() {
			return
		}
		if s.keeper != nil {
			s.keeper.flush()
		}
		if s.name == mainWindow && h.keepInTray() {
			e.Cancel()
			w.Hide()
			return
		}
		h.closed(s.name)
	})
	time.AfterFunc(showAfter, func() { h.show(s.name) })
	return w, nil
}

// show shows a window once: when its page says it has rendered, or
// showAfter its opening, whichever is first.
func (h *host) show(name string) {
	h.mu.Lock()
	w, ok := h.open[name]
	shown := h.ready[name]
	if ok {
		h.ready[name] = true
	}
	h.mu.Unlock()
	if ok && !shown {
		w.Show()
		w.Focus()
	}
}

// keepInTray reports whether closing the main window hides it: the user
// chose it, and a panel hosts the tray icon to bring it back (ADR-0060).
func (h *host) keepInTray() bool {
	if h.stopped.Load() || h.tray == nil || h.hosts == nil {
		return false
	}
	path, err := config.AppConfigFile(h.getenv)
	return err == nil && settings.TrayPreference(path) && h.hosts.Hosted()
}

// closed forgets a window that is closing, closes the windows that go with
// it, and quits the app with its last window.
func (h *host) closed(name string) {
	h.mu.Lock()
	delete(h.open, name)
	delete(h.composeIDs, name)
	delete(h.ready, name)
	var with []application.Window
	for _, other := range closesWith(name) {
		if w, ok := h.open[other]; ok {
			with = append(with, w)
		}
	}
	last := len(h.open) == 0
	quitting := h.quitting
	h.mu.Unlock()
	if quitting != nil {
		// A window that closed has nothing left to save: its own close
		// asked before losing anything.
		quitting.answer(name, true)
	}
	for _, w := range with {
		w.Close()
	}
	if last && !h.stopped.Swap(true) {
		go h.app.Quit()
	}
}

// closesWith names the windows that close with the window named closed: the
// settings window belongs to the main window, which opens it on first run,
// so it goes when the main window does. Compose, event and reminder windows
// are the user's and outlive it.
func closesWith(closed string) []string {
	if closed == mainWindow {
		return []string{settingsWindow}
	}
	return nil
}

// openMain opens the main window as the device kept it: at its last size,
// maximized if it was (windowstate.go).
func (h *host) openMain() {
	s := spec{name: mainWindow, title: "Frostmail", width: mainWidth, height: mainHeight, minW: mainLeastWidth, minH: mainMinHeight}
	if path, err := windowStateFile(h.getenv); err == nil {
		h.mu.Lock()
		if h.keeper == nil {
			h.keeper = newWindowKeeper(path, func(err error) { h.app.Logger.Warn("keeping the window's size", "err", err) })
		}
		s.keeper = h.keeper
		h.mu.Unlock()
		s.width, s.height = s.keeper.kept().size()
	}
	if _, err := h.openWindow(s); err != nil {
		h.app.Logger.Error("open the main window", "err", err)
	}
}

// composeWindow finds the editor that currently owns the draft, even if
// its native window name was assigned to an earlier draft.
func (h *host) composeWindow(draft int64, movedFrom *int64) (application.Window, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for name, id := range h.composeIDs {
		if id == draft {
			return h.open[name], nil
		}
	}
	// The replacement can already be listed by maild while the original
	// editor is still awaiting the move reply. Raise that editor.
	if movedFrom != nil {
		for name, id := range h.composeIDs {
			if id == *movedFrom {
				return h.open[name], nil
			}
		}
	}
	if _, occupied := h.composeIDs[fmt.Sprintf("compose-%d", draft)]; occupied {
		return nil, fmt.Errorf("draft %d moved to another account", draft)
	}
	return nil, nil
}

func (h *host) moveCompose(name string, oldID, newID int64) error {
	if oldID <= 0 || newID <= 0 || oldID == newID {
		return fmt.Errorf("invalid Compose draft IDs")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	current := h.composeIDs[name]
	if current == newID {
		return nil
	}
	if current != oldID {
		return fmt.Errorf("this window does not show draft %d", oldID)
	}
	for other, id := range h.composeIDs {
		if other != name && id == newID {
			return fmt.Errorf("draft %d already has a Compose window", newID)
		}
	}
	h.composeIDs[name] = newID
	return nil
}

// openCompose opens a draft in its compose window, compose-<id>, or raises
// the window that already shows it. fresh says the draft was just created:
// it is discarded when its window closes untouched. Dropped files reach the
// page as paths only where maild can read them: a maild behind lodge, and
// the Flatpak's, take bytes, which the page reads itself.
func (h *host) openCompose(draft int64, fresh bool, maild *string, movedFrom *int64) error {
	if draft <= 0 {
		return fmt.Errorf("%d is not a draft", draft)
	}
	h.composeOpen.Lock()
	defer h.composeOpen.Unlock()
	w, err := h.composeWindow(draft, movedFrom)
	if err != nil {
		return err
	}
	if w != nil {
		raise(w)
		return nil
	}
	g, err := h.connection()
	if err != nil {
		return err
	}
	_, err = h.openWindow(spec{
		name: fmt.Sprintf("compose-%d", draft), title: "New Message",
		width: 720, height: 560, minW: 480, minH: 360,
		fileDrop: !g.Remote && !g.Flatpak,
		role:     role{Compose: &draft, Fresh: fresh, Maild: maild},
	})
	return err
}

// eventLabel reports whether label names an event editor window:
// event-<id>, event-<id>-<occurrence> or event-new-<n>.
func eventLabel(label string) bool {
	rest, ok := strings.CutPrefix(label, "event-")
	if !ok || rest == "" {
		return false
	}
	for _, c := range rest {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// openEvent opens an event in its editor window (docs/specs/pim-ui.md,
// Event editor window), or raises the window that already shows it.
func (h *host) openEvent(label string, target json.RawMessage, title string, maild *string) error {
	if !eventLabel(label) {
		return fmt.Errorf("%s is not an event window", label)
	}
	if !json.Valid(target) {
		return fmt.Errorf("the event to open is not JSON")
	}
	if title == "" {
		title = "Event"
	}
	_, err := h.openWindow(spec{
		name: label, title: title, width: 480, height: 600, minW: 420, minH: 480,
		role: role{Event: target, Maild: maild},
	})
	return err
}

// settingsPanes are the settings window's panes
// (docs/specs/settings-ui.md, Layout), the only ones openSettings takes.
var settingsPanes = []string{"general", "accounts", "signatures", "snippets", "rules", "signin", "server"}

// settingsPane is the pane an opener names, when it is one of the window's
// own, so that a value from a page never reaches another page as anything
// else.
func settingsPane(pane string) (string, error) {
	if pane == "" {
		return "", nil
	}
	for _, known := range settingsPanes {
		if known == pane {
			return known, nil
		}
	}
	return "", fmt.Errorf("%s is not a settings pane", pane)
}

// openSettings opens the settings window on the pane its opener names, or
// on Accounts without one, or raises it when it is open and tells it the
// named pane.
func (h *host) openSettings(pane string) error {
	pane, err := settingsPane(pane)
	if err != nil {
		return err
	}
	if w, ok := h.window(settingsWindow); ok {
		raise(w)
		if pane != "" {
			w.EmitEvent(eventSettingsPane, pane)
		}
		return nil
	}
	_, err = h.openWindow(spec{
		name: settingsWindow, title: "Settings", width: 760, height: 560, minW: 640, minH: 440,
		role: role{Settings: true, Pane: pane},
	})
	return err
}

// openReminders opens the reminder window, which floats over the others, or
// raises it (docs/specs/pim-ui.md, Reminder window).
func (h *host) openReminders() error {
	_, err := h.openWindow(spec{
		name: remindersWindow, title: "Reminders", width: 380, height: 300, minW: 320, minH: 160,
		onTop: true, role: role{Reminders: true},
	})
	return err
}

// openActivity opens the activity window, which shows what maild does in
// the background (ADR-0055), or raises it.
func (h *host) openActivity() error {
	_, err := h.openWindow(spec{
		name: activityWindow, title: "Activity", width: 560, height: 460, minW: 420, minH: 260,
		role: role{Activity: true},
	})
	return err
}
