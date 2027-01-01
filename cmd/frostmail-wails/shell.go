package main

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity/entry"
	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/announce"
	"github.com/frostyard/frostmail/internal/desktop/mail"
	"github.com/frostyard/frostmail/internal/desktop/opener"
	"github.com/frostyard/frostmail/internal/desktop/settings"
	"github.com/frostyard/frostmail/internal/render"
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

// OpenPart opens a cached attachment. Attached mail returns a local reader
// page; only other allowlisted files go to the system's handler.
func (s *Shell) OpenPart(ctx context.Context, path string, attachedMail bool) (*render.AttachedMessage, error) {
	paths, err := config.Resolve(s.h.getenv)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(paths.CacheDir, "parts")
	full, status := resolvePart(root, path, false)
	if status != 200 {
		return nil, fmt.Errorf("cannot open %s (%d)", path, status)
	}
	if attachedMail || strings.EqualFold(filepath.Ext(full), ".eml") {
		depth := 1
		if sub, ok := strings.CutPrefix(path, "attached/"); ok {
			level, _, _ := strings.Cut(sub, "/")
			parent, err := strconv.Atoi(level)
			if err != nil || parent < 1 || parent >= render.MaxAttachedDepth {
				return nil, render.ErrAttachedDeep
			}
			depth = parent + 1
		}
		info, err := os.Stat(full)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("attached message is not a regular file")
		}
		if info.Size() > render.MaxAttachedBytes {
			return nil, render.ErrAttachedLarge
		}
		in, err := os.Open(full)
		if err != nil {
			return nil, err
		}
		defer in.Close()
		return render.ReadAttached(ctx, &render.PartsCache{Root: root}, in, depth)
	}
	if full, err = mail.AttachmentOpener(root).CheckFile(full); err != nil {
		return nil, err
	}
	return nil, s.h.openTarget(full, true)
}

// InFlatpak reports whether the app runs in either Frostmail Flatpak.
func (s *Shell) InFlatpak() bool { return inAppFlatpak(s.h.getenv) }

// Note is one note of message.announced.
type Note struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	MessageID *int64 `json:"messageId"`
}

// NotifyMail shows the notes of one announcement of maild (docs/design/desktop.md,
// Notifications). A click opens the message, as --open-message does; an
// account's group note opens All Inboxes, and the next one replaces it.
func (s *Shell) NotifyMail(accountID int64, notes []Note) error {
	origin := "local"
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
func (s *Shell) OpenCompose(draftID int64, fresh bool) error {
	return s.h.openCompose(draftID, fresh)
}

// RebindCompose lets the calling editor take a locally confirmed draft
// without opening another window that can edit the same draft.
func (s *Shell) RebindCompose(ctx context.Context, oldID, newID int64) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	return s.h.rebindCompose(w.Name(), oldID, newID)
}

// ReleaseCompose frees the calling editor's hold on the old draft after
// it has attempted to discard that draft.
func (s *Shell) ReleaseCompose(ctx context.Context, oldID, newID int64) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	s.h.releaseCompose(w.Name(), oldID, newID)
	return nil
}

// OpenEvent opens an event in its editor window.
func (s *Shell) OpenEvent(label string, target json.RawMessage, title string) error {
	return s.h.openEvent(label, target, title)
}

// EditorOpen reports whether any compose or event editor window is open.
func (s *Shell) EditorOpen() bool {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	for name := range s.h.open {
		if strings.HasPrefix(name, "compose-") || eventLabel(name) {
			return true
		}
	}
	return false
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
type activityNames struct {
	accounts     map[int64]string
	mailboxes    map[int64]string
	mailboxPaths map[string]string
}

func (n activityNames) Account(id int64) string          { return n.accounts[id] }
func (n activityNames) Mailbox(id int64) string          { return n.mailboxes[id] }
func (n activityNames) MailboxByPath(path string) string { return n.mailboxPaths[path] }

// ActivityLines writes entries of maild's activity as the console's lines.
// An entry holds no text (ADR-0055): the one formatter of every client
// writes it (internal/activity/entry, Line), so the page asks for the
// lines and writes none itself. entries is the JSON array maild sent, at
// most entry.MaxRecent of them; accounts and mailboxes name what the
// entries mention by id, and mailboxPaths names mailboxes by server path.
func (s *Shell) ActivityLines(entries json.RawMessage, accounts, mailboxes map[int64]string, mailboxPaths map[string]string) ([]ActivityLine, error) {
	return activityLines(entries, activityNames{accounts: accounts, mailboxes: mailboxes, mailboxPaths: mailboxPaths})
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

// TakeMailto gives the main page the pending mail links once, after it can
// compose with its current connection to maild.
func (s *Shell) TakeMailto(ctx context.Context) []api.DraftCreateParams {
	if w, err := window(ctx); err != nil || w.Name() != mainWindow {
		return nil
	}
	return s.h.takeMailto()
}

// HostImportAvailable reports whether the welcome can offer to import
// into the Flatpak's own store. The development bundle uses the host's
// socket. Neither bundle checks the host's database here.
func (s *Shell) HostImportAvailable() bool {
	return config.InFlatpak(s.h.getenv) && s.h.getenv("FROSTMAIL_SOCKET") == ""
}

// UseThisComputer leaves a server that app.json still selects, when the user
// asks for it (ADR-0085): it sets the file aside, then starts the release
// Flatpak's maild, which the launcher did not start with that selection.
// Any other maild is the host's to run. Without such a selection it does nothing.
func (s *Shell) UseThisComputer(ctx context.Context) error {
	err := config.CheckLocalDesktop(s.h.getenv)
	if !errors.Is(err, config.ErrServerMode) {
		return err
	}
	if err := config.SetAsideServerSelection(s.h.getenv); err != nil {
		return err
	}
	if !s.HostImportAvailable() {
		return nil
	}
	return s.h.startMaild(ctx)
}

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

// MainQuitState records the main page's acknowledgement or final answer to Quit.
func (s *Shell) MainQuitState(ctx context.Context, id int, state string) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	if w.Name() == mainWindow && state != "ask" {
		s.h.pageQuitState(w.Name(), id, state)
	}
	return nil
}

// EventQuitState records the calling editor's acknowledgement or veto, and
// raises the window when the acknowledgement says it needs a decision.
func (s *Shell) EventQuitState(ctx context.Context, id int, state string) error {
	w, err := window(ctx)
	if err != nil {
		return err
	}
	if eventLabel(w.Name()) && (state == "ack" || state == "ask" || state == "keep") {
		s.h.pageQuitState(w.Name(), id, state)
	}
	return nil
}

// QuitSaved is the calling compose window's final answer to a Quit.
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
