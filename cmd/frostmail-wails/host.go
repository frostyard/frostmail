package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/conn"
	"github.com/frostyard/frostmail/internal/desktop/icons"
	"github.com/frostyard/frostmail/internal/desktop/launcher"
	"github.com/frostyard/frostmail/internal/desktop/opener"
	"github.com/frostyard/frostmail/internal/desktop/settings"
	"github.com/frostyard/frostmail/internal/desktop/trayhost"
)

// host is the app behind its windows: which maild they reach, the
// connections they hold, the windows that are open, the tray, the launcher's
// count and the notifications. The page reaches it only through Shell's
// methods and the "maild" stream.
type host struct {
	getenv     func(string) string
	socketLost func(error)
	app        *application.App
	notes      *notifications.NotificationService

	// mode is held for writing through a change of maild, from its first
	// write of app.json to the end of every window's connection, and for
	// reading while a connection reads the choice: no window connects to a
	// maild that a failed change then writes back (bridge.go).
	mode       sync.RWMutex
	generation atomic.Uint64

	composeOpen sync.Mutex // serializes Compose lookup and window creation

	mu         sync.Mutex
	conns      map[uint64]func() // each open connection's end, by its number
	nextID     uint64
	open       map[string]application.Window // the app's windows, by name
	composeIDs map[string]int64              // current draft ID by native Compose window name
	ready      map[string]bool               // the windows that are shown
	launch     launch                        // the launch's request, until the main window takes it
	unread     atomic.Int64
	badge      *launcher.Entry
	tray       *application.SystemTray
	hosts      *trayhost.Hosts
	menus      menus
	stopped    atomic.Bool
	// keeper keeps the main window's size between runs (windowstate.go).
	keeper *windowKeeper
	// quitting is the Quit that waits for the compose windows' saves, if
	// one does (quit.go).
	quitting *quitWait
	// sink is the proxy every web view is given, which sends nothing on
	// (sink.go). newApp opens it; a developer's run has none.
	sink *sink
}

func newHost(getenv func(string) string, socketLost func(error)) *host {
	return &host{
		getenv:     getenv,
		socketLost: socketLost,
		conns:      map[uint64]func(){},
		open:       map[string]application.Window{},
		ready:      map[string]bool{},
		composeIDs: map[string]int64{},
	}
}

// start gives the app its stream, its tray, its launcher count and its main
// window. It runs before app.Run, which makes the windows.
func (h *host) start(app *application.App) {
	h.app = app
	app.HandleStream(bridgeStream, h.handleMaild)
	h.badge = launcher.Open(slog.Default(), h.unread.Load)
	app.OnShutdown(func() {
		h.stopped.Store(true)
		h.mu.Lock()
		keeper := h.keeper
		h.mu.Unlock()
		if keeper != nil {
			keeper.flush()
		}
		h.badge.Close()
		h.closeConnections()
	})
	h.notes.OnNotificationResponse(func(r notifications.NotificationResult) {
		if r.Error != nil {
			return
		}
		h.openMessage(noteMessage(r.Response.UserInfo))
	})
	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		app.Event.Emit(eventChrome, h.chrome())
	})
	h.startTray()
	h.openMain()
}

// startTray shows the tray icon with its menu. Closing the main window
// keeps the app there only when the user chose it and a panel hosts the
// icon (ADR-0060); the choice is read at each close.
func (h *host) startTray() {
	h.hosts = trayhost.New()
	tray := h.app.SystemTray.New()
	tray.SetIcon(icons.Tray())
	tray.SetTooltip("Frostmail")
	menu := h.app.NewMenu()
	menu.Add("Open Frostmail").OnClick(func(*application.Context) { h.openMessage(0) })
	menu.Add("New Message").OnClick(func(*application.Context) { h.command("compose") })
	menu.Add("Get Mail").OnClick(func(*application.Context) { h.command("getMail") })
	menu.AddSeparator()
	menu.Add("Quit Frostmail").OnClick(func(*application.Context) { h.quit() })
	tray.SetMenu(menu)
	tray.OnClick(func() { h.openMessage(0) })
	h.tray = tray
}

// command asks the main window's page to run one of its commands
// (frontend/src/lib/keymap.ts), showing the window first.
func (h *host) command(kind string) {
	h.openMessage(0)
	if w, ok := h.window(mainWindow); ok {
		w.EmitEvent(eventCommand, kind)
	}
}

// setUnread shows the All Inboxes count on the launcher icon, on Windows'
// taskbar button and in the tray's tooltip.
func (h *host) setUnread(n int64) {
	if n < 0 {
		n = 0
	}
	if h.unread.Swap(n) == n {
		return
	}
	h.badge.Changed()
	h.taskbarCount(n)
	if h.tray != nil {
		tip := "Frostmail"
		if n > 0 {
			tip = fmt.Sprintf("Frostmail · %d unread", n)
		}
		h.tray.SetTooltip(tip)
	}
}

// launch is what a launch of the app asks the main window for: a message
// to open (--open-message <id>), or to reply to (--reply-message <id>, the
// Reply of maild's own notification). The zero launch asks for the window
// alone.
type launch struct {
	Message int64 `json:"message"`
	Reply   bool  `json:"reply"`
}

// openMessage brings the main window forward, at message when it is one:
// a notification's click, the tray.
func (h *host) openMessage(message int64) { h.openLaunch(launch{Message: message}) }

// openLaunch brings the main window forward and hands it a launch's
// request. With no main window the request waits for the one it opens.
func (h *host) openLaunch(l launch) {
	w, ok := h.window(mainWindow)
	if !ok {
		h.mu.Lock()
		if l.Message > 0 {
			h.launch = l
		}
		h.mu.Unlock()
		h.openMain()
		return
	}
	w.UnMinimise()
	w.Show()
	w.Focus()
	switch {
	case l.Message <= 0:
	case l.Reply:
		w.EmitEvent(eventOpenMessage, l)
	default:
		w.EmitEvent(eventOpenMessage, l.Message)
	}
}

// secondLaunch is another launch of the app (single instance): show the
// main window and pass on its request.
func (h *host) secondLaunch(args []string) {
	h.openLaunch(openRequest(args))
}

// openRequest is what a launch's arguments ask for: the first
// --open-message <id> or --reply-message <id>. An id that is no message's
// asks for the window alone.
func openRequest(args []string) launch {
	for i, a := range args {
		if a != "--open-message" && a != "--reply-message" {
			continue
		}
		if i+1 < len(args) {
			if id, err := strconv.ParseInt(args[i+1], 10, 64); err == nil && id > 0 {
				return launch{Message: id, Reply: a == "--reply-message"}
			}
		}
		return launch{}
	}
	return launch{}
}

// startupMessage is what the app was started for, once.
func (h *host) startupMessage() launch {
	h.mu.Lock()
	defer h.mu.Unlock()
	l := h.launch
	h.launch = launch{}
	return l
}

// noteMessage is the message a notification opens, from the data it was
// sent with; 0 opens All Inboxes.
func noteMessage(info map[string]any) int64 {
	switch v := info["message"].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case string:
		id, _ := strconv.ParseInt(v, 10, 64)
		return id
	}
	return 0
}

// keyBindings are the keys the shell takes before the page: none of the
// page's own (frontend/src/lib/keymap.ts), only what a native app has.
func (h *host) keyBindings() map[string]func(application.Window) {
	keys := map[string]func(application.Window){
		"ctrl+q": func(application.Window) { h.quit() },
	}
	if h.getenv("FROSTMAIL_DEVTOOLS") == "1" {
		keys["ctrl+shift+i"] = func(w application.Window) { w.OpenDevTools() }
	}
	return keys
}

// changeServer changes the app's choice of maild
// (docs/specs/settings-ui.md, Server pane), then ends every window's
// connection when the maild now chosen differs, so each reconnects to it. In
// the Flatpak the change is the ordered one of ADR-0046
// (settings.ChangeServer). One change runs at a time, and no window
// connects in the middle of one.
func (h *host) changeServer(next conn.AppConfig) error {
	path, err := config.AppConfigFile(h.getenv)
	if err != nil {
		return err
	}
	next.Lodge = strings.TrimSpace(next.Lodge)
	if next.Lodge != "" {
		if _, err := conn.ParseLodge(next.Lodge); err != nil {
			return err
		}
	}
	h.mode.Lock()
	defer h.mode.Unlock()
	moved, err := settings.ChangeServer(settings.Options{
		ConfigFile: path,
		StopLocal:  func(ctx context.Context) error { return run(ctx, "mailctl", "shutdown") },
		StartLocal: func(ctx context.Context) error { return run(ctx, "frostmail", "--start-maild") },
	}, config.InFlatpak(h.getenv), next)
	if moved {
		h.generation.Add(1)
		h.closeConnections()
	}
	return err
}

// run runs a command of the Flatpak's own and gives its output as the error.
func run(ctx context.Context, name string, arg ...string) error {
	cmd := exec.CommandContext(ctx, name, arg...)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) > 0 {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return err
}

// linkAsked is a link that a page asked a window for, as every link of the
// reader's message frame does: on the user's own press, and after the
// opener's check, it opens in the system's handler (ADR-0036). What was
// asked and what became of it is logged for debugging, which is also where
// the live tests read what the web view's handler received. It is called
// on the window's thread, so the opening is not.
func (h *host) linkAsked(target string, gesture bool) {
	if !gesture {
		h.app.Logger.Debug("a link was not opened", "target", target, "why", "no press of the user's asked for it")
		return
	}
	link, err := (opener.Opener{}).CheckURL(target)
	if err != nil {
		h.app.Logger.Debug("a link was not opened", "target", target, "why", err.Error())
		return
	}
	h.app.Logger.Debug("a link opens", "target", target)
	go func() {
		if err := h.openTarget(link, false); err != nil {
			h.app.Logger.Warn("open a link", "err", err)
		}
	}()
}

// openTarget hands a checked link or file to the system's handler, or, with
// FROSTMAIL_OPEN_LOG set, appends it to that file instead: the tests'
// stand-in for the handlers (docs/design/testing.md).
func (h *host) openTarget(target string, file bool) error {
	if log := h.getenv("FROSTMAIL_OPEN_LOG"); log != "" {
		f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return fmt.Errorf("FROSTMAIL_OPEN_LOG: %w", err)
		}
		_, err = fmt.Fprintln(f, target)
		return errors.Join(err, f.Close())
	}
	if file {
		return h.app.Browser.OpenFile(target)
	}
	return h.app.Browser.OpenURL(target)
}
