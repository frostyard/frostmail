//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

const liveComposeBody = `[aria-label="Message body"]`

func TestComposeNativeEditing(t *testing.T) {
	serveLiveCompose(t, &closeDraftRPC{})
	w := openLiveDropReply(t, 485)
	wid := liveMenuWindow(t, w)
	liveMenuClick(t, w, wid, liveComposeBody, "1")
	xdotool(t, "key", "ctrl+semicolon")
	waitFor(t, "Ctrl+; to open the GTK emoji chooser", func() bool { return liveEmoji(w) })
	xdotool(t, "key", "Escape")
	waitFor(t, "the emoji chooser to close", func() bool { return !liveEmoji(w) })

	// A dead key goes through GTK's input method. Copy and paste then use
	// the same native shortcut translation that the menu fix leaves in place.
	liveMenuClick(t, w, wid, liveComposeBody, "1")
	defer xdotool(t, "key", "Escape")
	firstLine := func() string {
		return askIn(t, w, `return document.querySelector('`+liveComposeBody+`').firstElementChild?.textContent`)
	}
	// xdotool's default 12 ms between keys is too fast for the dead key on a
	// loaded machine: GTK dropped it and the line read "ae". Type at a slower
	// pace so the dead key composes through GTK's input method.
	xdotool(t, "key", "--delay", "200", "a", "dead_acute", "e")
	waitFor(t, "typing and dead-key composition", func() bool { return firstLine() == `"aé"` })
	xdotool(t, "key", "Home", "shift+End", "ctrl+c", "End", "ctrl+v")
	waitFor(t, "copy and paste in the compose body", func() bool { return firstLine() == `"aéaé"` })

	liveMenuClick(t, w, wid, liveComposeBody, "3")
	waitFor(t, "WebKit's compose right-click menu", func() bool { return liveMenuOpen(w) })
	if liveStrayMenu(w) {
		t.Error("right click opened the hidden text view's menu")
	}
}

func liveMenuWindow(t *testing.T, w application.Window) string {
	t.Helper()
	raise(w)
	live.host.setTitle(w, w.Name())
	id := xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^"+regexp.QuoteMeta(w.Name())+"$")
	xdotool(t, "windowactivate", "--sync", id)
	return id
}

func liveMenuClick(t *testing.T, w application.Window, id, selector, button string) {
	t.Helper()
	point := askIn(t, w, fmt.Sprintf(`const r=document.querySelector(%q)?.getBoundingClientRect();
		return r && [Math.round(r.left+Math.min(20,r.width/2)), Math.round(r.top+Math.min(12,r.height/2))]`, selector))
	var x, y int
	if _, err := fmt.Sscanf(point, "[%d,%d]", &x, &y); err != nil {
		t.Fatalf("no point for %s: %s", selector, point)
	}
	xdotool(t, "mousemove", "--window", id, strconv.Itoa(x), strconv.Itoa(y), "click", button)
}

// TestContextMenuKeys presses the real shortcuts in the real window. The
// failure on main is a mapped GTK menu under a GtkTextView, not a missing
// DOM event or a screenshot comparison.
func TestContextMenuKeys(t *testing.T) {
	ready(t)
	srv := rpctest.Start(t)
	ctx := t.Context()
	mail := srv.Dial(t)
	const address = "me@mailtest.test"
	account, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: address,
		IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: address},
		SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeTLS, Username: address},
	})
	if err != nil {
		t.Fatal(err)
	}
	blob, err := srv.Blobs.Put(ctx, strings.NewReader("From: Ann <ann@mailtest.test>\r\nTo: "+address+
		"\r\nSubject: Plans\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>How about Saturday?</p>"))
	if err != nil {
		t.Fatal(err)
	}
	var inbox, message int64
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		mb, err := tx.ReplaceMailboxes(ctx, account.ID, []store.ServerMailbox{
			{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true},
		})
		if err != nil {
			return err
		}
		inbox = mb[0].ID
		ids, err := tx.InsertHeaders(ctx, account.ID, inbox, []store.MessageHeader{{
			UID: 1, Subject: "Plans", InternalDate: time.Now(), MessageID: "plans@mailtest.test",
			From: store.Address{Name: "Ann", Addr: "ann@mailtest.test"}, Flags: store.Flags{Seen: true},
		}})
		if err != nil {
			return err
		}
		message = ids[0]
		return tx.SetBody(ctx, message, blob)
	}); err != nil {
		t.Fatal(err)
	}
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^Frostmail$"))[0]
	xdotool(t, "windowactivate", "--sync", wid)
	const aggregate = `[data-key="all-inboxes"]`
	const pane = `section[aria-label="Message"]`
	const frame = `iframe[title="Message"]`
	row := fmt.Sprintf(`[data-message-id="%d"]`, message)
	mailbox := fmt.Sprintf(`[role="tree"] [data-key="mailbox:%d"]`, inbox)
	favorite := fmt.Sprintf(`[role="tree"] [data-key="favorite:%d"]`, inbox)
	present := func(t *testing.T, selector string) bool {
		return askIn(t, w, fmt.Sprintf(`return !!document.querySelector(%q)`, selector)) == "true"
	}
	waitFor(t, "the seeded message and mailbox", func() bool {
		return present(t, row) && present(t, mailbox)
	})

	// Go test qualifies Wails' real binding with the import path. Change
	// only the binding name, not the keys, menu contents or chosen item.
	ask(t, fmt.Sprintf(`const fetch = window.fetch;
		window.restoreMenuTestFetch = () => { window.fetch = fetch; };
		window.fetch = (url, options) => {
			if (new URL(url, location.href).pathname === '/wails/runtime' && typeof options?.body === 'string') {
				options = {...options, body: options.body.replace('"main.Shell.ContextMenu"', JSON.stringify(%q))};
			}
			return fetch(url, options);
		};`, reflect.TypeFor[Shell]().PkgPath()+".Shell.ContextMenu"))
	t.Cleanup(func() { ask(t, `window.restoreMenuTestFetch(); delete window.restoreMenuTestFetch`) })

	t.Run("All Inboxes", func(t *testing.T) {
		noKeyboardMenu(t, w, wid, aggregate, aggregate)
	})
	liveMenuClick(t, w, wid, row, "1")
	waitFor(t, "the HTML message in the reader", func() bool { return present(t, frame) })
	t.Run("reading pane", func(t *testing.T) { noKeyboardMenu(t, w, wid, pane, pane) })
	t.Run("reading frame", func(t *testing.T) { noKeyboardMenu(t, w, wid, frame, frame) })

	for i, key := range []string{"shift+F10", "Menu"} {
		t.Run("message/"+key, func(t *testing.T) {
			liveMenuClick(t, w, wid, row, "1")
			defer xdotool(t, "key", "Escape")
			// A quick Down after opening must go to the app menu. One
			// Down chooses Reply All, two choose Forward.
			keys := []string{key, "Down"}
			kind := api.DraftKindReplyall
			if i == 1 {
				keys = append(keys, "Down")
				kind = api.DraftKindForward
			}
			xdotool(t, append([]string{"key", "--delay", "60"}, keys...)...)
			waitNativeMenu(t, w)
			xdotool(t, "key", "Return")
			waitFor(t, string(kind)+" draft chosen by Down and Enter", func() bool {
				drafts, err := mail.Draft().List(ctx, &api.DraftListParams{})
				for _, draft := range drafts {
					if err == nil && draft.Kind == kind {
						return true
					}
				}
				return false
			})
		})
	}
	for i, key := range []string{"shift+F10", "Menu"} {
		t.Run("mailbox/"+key, func(t *testing.T) {
			liveMenuClick(t, w, wid, mailbox, "1")
			defer xdotool(t, "key", "Escape")
			waitFor(t, "the addressed mailbox to be selected", func() bool {
				return present(t, mailbox+`[aria-selected="true"]`)
			})
			xdotool(t, "key", key)
			waitNativeMenu(t, w)
			// Seen Inbox: New Mailbox and Add/Remove Favorite are the
			// only enabled rows. This activates the second one.
			xdotool(t, "key", "Home", "Down", "Return")
			waitFor(t, "the mailbox's Favorite to toggle", func() bool { return present(t, favorite) == (i == 0) })
		})
	}

	// The next tests use a different socket but inherit this main window.
	liveMenuClick(t, w, wid, aggregate, "1")
	waitFor(t, "All Inboxes restored for later tests", func() bool {
		return present(t, aggregate+`[aria-selected="true"]`) && present(t, row)
	})

	for i := 1; i <= 2; i++ {
		t.Run(fmt.Sprintf("new compose window %d", i), func(t *testing.T) {
			draft, err := mail.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &account.ID})
			if err != nil {
				t.Fatal(err)
			}
			if err := live.host.openCompose(draft.ID, true); err != nil {
				t.Fatal(err)
			}
			cw, ok := live.host.window(fmt.Sprintf("compose-%d", draft.ID))
			if !ok {
				t.Fatal("no compose window")
			}
			t.Cleanup(func() {
				live.app.Event.EmitEvent(&application.CustomEvent{Name: eventComposeCloseState, Sender: cw.Name(), Data: "finish"})
				waitFor(t, "the compose window to close", func() bool { _, open := live.host.window(cw.Name()); return !open })
			})
			waitFor(t, "the new compose body", func() bool {
				return cw.IsVisible() && askIn(t, cw, `return !!document.querySelector('`+liveComposeBody+`')`) == "true"
			})
			noKeyboardMenu(t, cw, liveMenuWindow(t, cw), liveComposeBody, liveComposeBody)
		})
	}
}

func noKeyboardMenu(t *testing.T, w application.Window, id, selector, focus string) {
	t.Helper()
	for _, key := range []string{"shift+F10", "Menu"} {
		t.Run(key, func(t *testing.T) {
			liveMenuClick(t, w, id, selector, "1")
			waitFor(t, "focus in "+focus, func() bool {
				return askIn(t, w, fmt.Sprintf(`return document.activeElement.matches(%q)`, focus)) == "true"
			})
			seen, stop := watchLiveMenuKey(w)
			defer stop()
			defer xdotool(t, "key", "Escape")
			xdotool(t, "key", key)
			waitFor(t, "GTK to receive "+key, seen)
			if liveStrayMenu(w) {
				t.Fatal("keyboard shortcut opened the hidden GTK text view's menu")
			}
			if liveMenuOpen(w) {
				t.Fatal("keyboard shortcut opened a menu where none is expected")
			}
		})
		waitFor(t, "menus to close", func() bool { return !liveStrayMenu(w) && !liveMenuOpen(w) })
	}
}

func waitNativeMenu(t *testing.T, w application.Window) {
	t.Helper()
	waitFor(t, "the app menu or an unexpected GTK text view menu", func() bool {
		return liveMenuOpen(w) || liveStrayMenu(w)
	})
	if liveStrayMenu(w) {
		t.Fatal("keyboard shortcut opened the hidden GTK text view's menu")
	}
}
