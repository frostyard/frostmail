package main

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity/entry"
	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/announce"
	"github.com/frostyard/frostmail/internal/desktop/conn"
	"github.com/frostyard/frostmail/internal/desktop/mail"
	"github.com/frostyard/frostmail/internal/desktop/opener"
	"github.com/frostyard/frostmail/internal/desktop/settings"
)

// Shell is what a page of the app may ask of the Go program: Wails binds
// its exported methods, and frontend/src/shell/core.ts calls them by name
// (TestShellMethods holds the two lists together). Every exported method is
// the page's to call, so each checks what it is given: a page shows mail,
// and mail is not trusted.
type Shell struct {
	h *host
}

// window is the window whose page made the call.
func window(ctx context.Context) (application.Window, error) {
	if w, ok := ctx.Value(application.WindowKey).(application.Window); ok && w != nil {
		return w, nil
	}
	return nil, errors.New("the call came from no window")
}

// OpenLink opens an http, https or mailto link in the system's handler: in
// the Flatpak that is the OpenURI portal.
func (s *Shell) OpenLink(link string) error {
	checked, err := (opener.Opener{}).CheckURL(link)
	if err != nil {
		return err
	}
	return s.h.openTarget(checked, false)
}

// OpenPart opens a part maild decoded into the parts cache (message.part)
// with the system's default application. For a maild behind lodge, whose
// cache is on lodge's machine, the part is first downloaded from lodge's
// content node by its contentPath. Paths outside the cache, and file types
// outside the attachments' list, are refused.
func (s *Shell) OpenPart(ctx context.Context, path string, contentPath, filename *string) error {
	g, err := s.h.connection()
	if err != nil {
		return err
	}
	if g.Remote {
		if contentPath == nil {
			return errors.New("maild did not name the part on lodge's content node")
		}
		lodge, err := conn.ParseLodge(*g.Lodge)
		if err != nil {
			return err
		}
		name := filepath.Base(filepath.FromSlash(path))
		if filename != nil && *filename != "" {
			name = *filename
		}
		dir, err := os.MkdirTemp("", "frostmail-attachment-")
		if err != nil {
			return err
		}
		full, err := lodge.Download(ctx, dir, *contentPath, name)
		if err == nil {
			full, err = mail.AttachmentOpener(dir).CheckFile(full)
		}
		if err != nil {
			_ = os.RemoveAll(dir)
			return err
		}
		return s.h.openTarget(full, true)
	}
	paths, err := config.Resolve(s.h.getenv)
	if err != nil {
		return err
	}
	root := filepath.Join(paths.CacheDir, "parts")
	full, status := resolvePart(root, path, false)
	if status != 200 {
		return fmt.Errorf("cannot open %s (%d)", path, status)
	}
	if full, err = mail.AttachmentOpener(root).CheckFile(full); err != nil {
		return err
	}
	return s.h.openTarget(full, true)
}

// SaveContent is Save As on a maild behind lodge: it downloads the message
// maild named on lodge's content node into the file the user chose. The
// maild on this machine writes that file itself (message.save).
func (s *Shell) SaveContent(ctx context.Context, contentPath, path string) error {
	g, err := s.h.connection()
	if err != nil {
		return err
	}
	if !g.Remote {
		return errors.New("Save As downloads only from a maild behind lodge")
	}
	lodge, err := conn.ParseLodge(*g.Lodge)
	if err != nil {
		return err
	}
	return lodge.SaveTo(ctx, contentPath, path)
}

// InFlatpak reports whether the app runs in its Flatpak (ADR-0046).
func (s *Shell) InFlatpak() bool { return config.InFlatpak(s.h.getenv) }

// Note is one note of message.announced.
type Note struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	MessageID *int64 `json:"messageId"`
}

// NotifyMail shows the notes of one announcement of a maild that has no
// desktop to notify on, a maild behind lodge (docs/design/desktop.md,
// Notifications). A click opens the message, as --open-message does; an
// account's group note opens All Inboxes, and the next one replaces it.
func (s *Shell) NotifyMail(accountID int64, notes []Note) error {
	g, err := s.h.connection()
	if err != nil {
		return err
	}
	origin := "local"
	if g.Lodge != nil {
		origin = *g.Lodge
	}
	var errs []error
	for _, n := range notes {
		var message int64
		if n.MessageID != nil && *n.MessageID > 0 {
			message = *n.MessageID
		}
		id := announce.MessageID(origin, message)
		if message == 0 {
			id = fmt.Sprintf("%s-a%d", id, accountID)
		}
		errs = append(errs, s.h.notes.SendNotification(notifications.NotificationOptions{
			ID: id, Title: n.Title, Body: n.Body, Data: map[string]any{"message": message},
		}))
	}
	return errors.Join(errs...)
}

// OpenCompose opens a draft in its compose window.
func (s *Shell) OpenCompose(draftID int64, fresh bool, maild *string, movedFrom *int64) error {
	return s.h.openCompose(draftID, fresh, maild, movedFrom)
}

// ComposeDraft returns the draft currently associated with the calling window,
// including after the webview restarts at its original address.
func (s *Shell) ComposeDraft(ctx context.Context) (int64, error) {
	w, err := window(ctx)
	if err != nil {
		return 0, err
	}
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	return s.h.composeIDs[w.Name()], nil
}

// MoveCompose records the current draft of the calling Compose window.
func (s *Shell) MoveCompose(ctx context.Context, oldID, newID int64) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	return s.h.moveCompose(w.Name(), oldID, newID)
}

// OpenEvent opens an event in its editor window.
func (s *Shell) OpenEvent(label string, target json.RawMessage, title string, maild *string) error {
	return s.h.openEvent(label, target, title, maild)
}

// OpenSettings opens the settings window, on the pane named.
func (s *Shell) OpenSettings(pane *string) error {
	if pane == nil {
		return s.h.openSettings("")
	}
	return s.h.openSettings(*pane)
}

// OpenActivity opens the activity window.
func (s *Shell) OpenActivity() error { return s.h.openActivity() }

// ActivityLine is one entry of maild's activity as the console shows it:
// where it happened, and what happened.
type ActivityLine struct {
	Seq    int64  `json:"seq"`
	Source string `json:"source"`
	Text   string `json:"text"`
}

// activityNames are the names a page gives for its accounts and mailboxes.
type activityNames struct{ accounts, mailboxes map[int64]string }

func (n activityNames) Account(id int64) string { return n.accounts[id] }
func (n activityNames) Mailbox(id int64) string { return n.mailboxes[id] }

// ActivityLines writes entries of maild's activity as the console's lines.
// An entry holds no text (ADR-0055): the one formatter of every client
// writes it (internal/activity/entry, Line), so the page asks for the
// lines and writes none itself. entries is the JSON array maild sent, at
// most entry.MaxRecent of them; accounts and mailboxes name what the
// entries mention by id.
func (s *Shell) ActivityLines(entries json.RawMessage, accounts, mailboxes map[int64]string) ([]ActivityLine, error) {
	return activityLines(entries, activityNames{accounts, mailboxes})
}

func activityLines(raw json.RawMessage, names activityNames) ([]ActivityLine, error) {
	var entries []api.ActivityEntry
	if err := jsonv2.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("the activity entries: %w", err)
	}
	if len(entries) > entry.MaxRecent {
		return nil, fmt.Errorf("%d activity entries, at most %d at a time", len(entries), entry.MaxRecent)
	}
	lines := make([]ActivityLine, 0, len(entries))
	for _, e := range entries {
		source, text := entry.Line(e, names)
		lines = append(lines, ActivityLine{Seq: e.Seq, Source: source, Text: text})
	}
	return lines, nil
}

// OpenReminders opens the reminder window.
func (s *Shell) OpenReminders() error { return s.h.openReminders() }

// StartupMessage returns what the app was started for, once: a message to
// open, or to reply to; null when the launch asked for neither.
func (s *Shell) StartupMessage() *launch {
	if l := s.h.startupMessage(); l.Message > 0 {
		return &l
	}
	return nil
}

// AppConfig is the app's choice of maild as the page reads and writes it:
// lodge's address, or null for the maild on this machine.
type AppConfig struct {
	Lodge *string `json:"lodge"`
}

// AppConfigGet reads the app's choice of maild.
func (s *Shell) AppConfigGet() (AppConfig, error) {
	path, err := config.AppConfigFile(s.h.getenv)
	if err != nil {
		return AppConfig{}, err
	}
	cfg, err := conn.ReadAppConfig(path)
	if err != nil {
		return AppConfig{}, err
	}
	if cfg.Lodge == "" {
		return AppConfig{}, nil
	}
	return AppConfig{Lodge: &cfg.Lodge}, nil
}

// AppConfigSet changes the app's choice of maild (host.changeServer).
func (s *Shell) AppConfigSet(cfg AppConfig) error {
	var next conn.AppConfig
	if cfg.Lodge != nil {
		next.Lodge = *cfg.Lodge
	}
	return s.h.changeServer(next)
}

// ServerFacts are the Server pane's local facts.
type ServerFacts struct {
	Flatpak   bool `json:"flatpak"`
	LocalData bool `json:"localData"`
}

// ServerFacts reads the environment and files' metadata only, so it answers
// while maild and lodge do not.
func (s *Shell) ServerFacts() ServerFacts {
	f := settings.FactsFrom(s.h.getenv)
	return ServerFacts{Flatpak: f.Flatpak, LocalData: f.LocalData}
}

// HostMailFound reports whether this computer also has a Frostmail
// installed outside Flatpak with mail (docs/specs/ui.md, First run, the
// move note).
func (s *Shell) HostMailFound() bool { return settings.FactsFrom(s.h.getenv).HostMail }

// Connection says which maild the app is set to reach, without connecting.
func (s *Shell) Connection() (greeting, error) { return s.h.connection() }

// SetWindowTitle names the calling window for the desktop's window list:
// the window draws its own title bar, so the page says what it shows.
func (s *Shell) SetWindowTitle(ctx context.Context, title string) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	if len(title) > 200 {
		title = title[:200]
	}
	s.h.setTitle(w, title)
	return nil
}

// WindowReady shows the calling window: its page has rendered.
func (s *Shell) WindowReady(ctx context.Context) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	s.h.show(w.Name())
	return nil
}

// ShowWindowMenu shows the desktop's own window menu (Move, Resize, Always
// on Top, Close) where the calling window was last pressed, as a right
// click on a native title bar does.
func (s *Shell) ShowWindowMenu(ctx context.Context) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	s.h.windowMenu(w)
	return nil
}

// Print shows the system's print dialog for the calling window's page,
// where the shell has one to show, and reports whether it did. With false
// the page prints its own way (window.print).
func (s *Shell) Print(ctx context.Context) (bool, error) {
	w, err := window(ctx)
	if err != nil {
		return false, err
	}
	return s.h.printPage(w)
}

// Chrome says how the desktop draws a window's frame and colors, so the
// page's title bars follow it (chrome.go).
func (s *Shell) Chrome() Chrome { return s.h.chrome() }

// ContextMenu shows items as the desktop's own menu at a point of the
// calling window, and answers the id of the item the user chose, or "" when
// the menu closed without a choice.
func (s *Shell) ContextMenu(ctx context.Context, items []MenuEntry, x, y int) (string, error) {
	w, err := window(ctx)
	if err != nil {
		return "", err
	}
	return s.h.popupMenu(ctx, w, items, x, y)
}

// QuitSaved is the calling compose window's answer to a Quit: whether
// maild holds what the window shows. The app quits when every compose
// window answered that it does (quit.go).
func (s *Shell) QuitSaved(ctx context.Context, saved bool) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	s.h.quitSaved(w.Name(), saved)
	return nil
}

// TrayChoice is this computer's choice of closing the main window to the
// tray (ADR-0060), and whether a panel hosts the tray icon now: without a
// host the window closes whatever the choice, since nothing would bring it
// back.
type TrayChoice struct {
	On     bool `json:"on"`
	Hosted bool `json:"hosted"`
}

// TrayChoice reads the choice. It is this computer's, kept beside
// app.json, not maild's.
func (s *Shell) TrayChoice() (TrayChoice, error) {
	path, err := config.AppConfigFile(s.h.getenv)
	if err != nil {
		return TrayChoice{}, err
	}
	hosted := s.h.tray != nil && s.h.hosts != nil && s.h.hosts.Hosted()
	return TrayChoice{On: settings.TrayPreference(path), Hosted: hosted}, nil
}

// SetTrayChoice keeps the choice. The next close of the main window reads
// it (host.keepInTray).
func (s *Shell) SetTrayChoice(on bool) error {
	path, err := config.AppConfigFile(s.h.getenv)
	if err != nil {
		return err
	}
	return settings.WriteTrayPreference(path, on)
}

// SetBadge shows the All Inboxes unread count on the launcher icon and the
// tray.
func (s *Shell) SetBadge(count int64) { s.h.setUnread(count) }
