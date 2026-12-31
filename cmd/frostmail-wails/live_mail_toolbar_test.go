//go:build integration && linux

package main

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestMailToolbarAtMinimumWidth(t *testing.T) {
	ready(t)
	srv := rpctest.Start(t)
	ctx := t.Context()
	mail := srv.Dial(t)
	const address = "me@mailtest.test"
	account, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: address,
		IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: address},
		SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeStartTLS, Username: address},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = srv.DB.Tx(ctx, func(tx *store.Tx) error {
		boxes, err := tx.ReplaceMailboxes(ctx, account.ID, []store.ServerMailbox{
			{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true},
			{Path: "Archive", Role: api.MailboxRoleArchive, Selectable: true},
		})
		if err != nil {
			return err
		}
		_, err = tx.InsertHeaders(ctx, account.ID, boxes[0].ID, []store.MessageHeader{{
			UID: 1, Subject: "Saturday plans", MessageID: "sat@mailtest.test", InternalDate: time.Now(),
			From: store.Address{Name: "Ann", Addr: "ann@mailtest.test"}, Flags: store.Flags{Seen: true},
		}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	const row = `document.querySelector('[role="option"][data-message-id]')`
	waitFor(t, "the mail row", func() bool { return ask(t, `return !!`+row) == "true" })
	ask(t, row+`.click()`)
	const find = `const bar = document.querySelector('[role="toolbar"][aria-label="Toolbar"]');
		const button = (name) => bar.querySelector('button[aria-label="' + name + '"]');`
	const visible = `const visible = node => {
		if (!node?.checkVisibility()) return false;
		const r = node.getBoundingClientRect();
		return r.left >= 0 && r.right <= innerWidth && r.width > 0 &&
			[r.left + 2, r.right - 2].every(x => node.contains(document.elementFromPoint(x, r.top + r.height / 2)));
	};`

	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	width, height := w.Size()
	t.Cleanup(func() { w.SetSize(width, height) })
	w.SetSize(1260, 780)
	waitFor(t, "the selected message's actions fitting at the wide size", func() bool {
		return ask(t, find+visible+`return visible(button('Reply')) && !button('More Toolbar Items')`) == "true"
	})

	windowID := xdotool(t, "search", "--onlyvisible", "--name", "^Frostmail$")
	xdotool(t, "windowactivate", "--sync", windowID)

	w.SetSize(mainMinWidth, mainMinHeight)
	waitFor(t, "the minimum window size", func() bool {
		return ask(t, fmt.Sprintf(`return innerWidth <= %d && innerHeight <= %d`, mainMinWidth, mainMinHeight)) == "true"
	})

	bindLiveToolbarMenu(t)
	check := func(t *testing.T) {
		t.Helper()
		// A resize can precede the toolbar's ResizeObserver delivery.
		ask(t, `await new Promise(requestAnimationFrame); await new Promise(requestAnimationFrame);`)
		if got := ask(t, find+visible+`
			const names = ['Toggle Sidebar', 'Get Mail', 'New Message', 'More Toolbar Items', 'To-Do Bar', 'Settings', 'Minimize', 'Maximize', 'Close'];
			const actions = [...bar.querySelectorAll('[data-message-actions] button[aria-label]')];
			return names.filter(name => !visible(button(name))).concat(
				actions.filter(node => !visible(node)).map(node => node.ariaLabel));`); got != "[]" {
			t.Fatalf("mail controls clipped or missing at minimum width: %s", got)
		}
		point := ask(t, find+`const r = button('More Toolbar Items').getBoundingClientRect();
			return [Math.round(r.x + r.width / 2), Math.round(r.y + r.height / 2)];`)
		var x, y int
		if _, err := fmt.Sscanf(point, "[%d,%d]", &x, &y); err != nil {
			t.Fatal(err)
		}
		xdotool(t, "mousemove", "--window", windowID, fmt.Sprint(x), fmt.Sprint(y), "click", "1")
		waitFor(t, "the native GTK menu to open", func() bool { return liveMenuOpen(w) })
		xdotool(t, "mousemove", "--window", windowID, "5", "485", "click", "1")
		waitFor(t, "the native GTK menu to close", func() bool {
			return !liveMenuOpen(w) && ask(t, find+`return button('More Toolbar Items').ariaExpanded === 'false'`) == "true"
		})
	}

	t.Run("default text", check)
	t.Run("200 percent text", func(t *testing.T) {
		const titleWidth = `const title = document.querySelector('[data-segment="list"] .text-toolbar-title');
			const range = document.createRange();
			range.selectNodeContents(title);
			const width = range.getBoundingClientRect().width;`
		before := ask(t, titleWidth+`return width`)
		setLiveTextZoom(w, 2)
		t.Cleanup(func() { setLiveTextZoom(w, 1) })
		waitFor(t, "WebKit to enlarge the title text", func() bool {
			return ask(t, titleWidth+fmt.Sprintf(`return width >= %s * 1.9`, before)) == "true"
		})
		check(t)
	})
}

func bindLiveToolbarMenu(t *testing.T) {
	t.Helper()
	// Wails binds main.Shell in the executable but uses the full import path
	// in a Go test binary. Forward this call under its test name, with the
	// same arguments, through Wails to the real Shell.ContextMenu.
	ask(t, fmt.Sprintf(`
		const fetch = window.fetch;
		window.restoreLiveMenuFetch = () => { window.fetch = fetch; };
		window.fetch = (url, options) => {
			if (new URL(url, location.href).pathname === '/wails/runtime' &&
				typeof options?.body === 'string' && options.body.includes('"main.Shell.ContextMenu"')) {
				options = {...options, body: options.body.replace('"main.Shell.ContextMenu"', JSON.stringify(%q))};
			}
			return fetch(url, options);
		};`, reflect.TypeFor[Shell]().PkgPath()+".Shell.ContextMenu"))
	t.Cleanup(func() { ask(t, `window.restoreLiveMenuFetch(); delete window.restoreLiveMenuFetch`) })
}

// getMailSyncRPC counts sync.now without letting the engine's timing decide
// when progress arrives. The test publishes status over the real RPC socket.
type getMailSyncRPC struct {
	api.SyncService
	calls     atomic.Int32
	accountID atomic.Int64
}

func (r *getMailSyncRPC) Now(_ context.Context, p *api.SyncNowParams) error {
	r.accountID.Store(p.AccountID)
	r.calls.Add(1)
	return nil
}

func TestGetMailKeyboardKeepsFocus(t *testing.T) {
	ready(t)
	rpc := &getMailSyncRPC{}
	srv := rpctest.StartWith(t, rpctest.Options{Services: func(s *api.Services) {
		rpc.SyncService = s.Sync
		s.Sync = rpc
	}})
	mail := srv.Dial(t)
	const address = "me@mailtest.test"
	account, err := mail.Account().Create(t.Context(), &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: address,
		IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: address},
		SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeStartTLS, Username: address},
	})
	if err != nil {
		t.Fatal(err)
	}
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	const button = `document.querySelector('[data-segment="sidebar"] button[aria-label="Get Mail"]')`
	waitFor(t, "the wide Get Mail button", func() bool { return ask(t, `return !!`+button) == "true" })
	windowID := xdotool(t, "search", "--onlyvisible", "--name", "^Frostmail$")
	xdotool(t, "windowactivate", "--sync", windowID)
	if got := ask(t, `window.liveGetMail = `+button+`; liveGetMail.focus();
		return document.activeElement === liveGetMail`); got != "true" {
		t.Fatalf("Get Mail could not take focus: %s", got)
	}
	t.Cleanup(func() { ask(t, `delete window.liveGetMail`) })
	if got := ask(t, `return liveGetMail.title`); got != `"Get Mail (Ctrl+Shift+N)"` {
		t.Fatalf("tooltip before a successful check: %s", got)
	}
	wantCheck := func(key string, want int32) {
		t.Helper()
		waitFor(t, key+" to ask maild to check mail", func() bool { return rpc.calls.Load() >= want })
		if got := rpc.accountID.Load(); got != account.ID {
			t.Fatalf("%s asked to check account %d; want %d", key, got, account.ID)
		}
	}
	publish := func(phase api.SyncPhase, last *time.Time) {
		t.Helper()
		ev, err := api.NewEnvelope(0, api.SyncProgress{Status: api.SyncStatus{
			AccountID: account.ID, Phase: phase, LastSyncAt: last,
		}})
		if err != nil {
			t.Fatal(err)
		}
		srv.Broker.Publish([]api.EventEnvelope{ev})
	}

	xdotool(t, "key", "space")
	wantCheck("Space", 1)
	publish(api.SyncPhaseSyncing, nil)
	waitFor(t, "the live checking status", func() bool {
		return ask(t, `const status = document.getElementById(liveGetMail.getAttribute('aria-describedby'));
			return status?.getAttribute('aria-live') === 'polite' && status.textContent === 'Checking for mail…'`) == "true"
	})
	if got := ask(t, `return document.activeElement === liveGetMail`); got != "true" {
		t.Fatalf("Get Mail lost focus during progress: %s", got)
	}
	if got := rpc.calls.Load(); got != 1 {
		t.Fatalf("one Space press made %d sync.now calls; want 1", got)
	}
	// Hold Enter during the check. Observe a real repeat and count native
	// clicks in the page, without a race against sync.now RPC delivery.
	ask(t, `const button = liveGetMail;
		const held = window.liveGetMailHeld = {repeated: false, released: false, clicks: 0};
		const keydown = e => { if (e.key === 'Enter' && e.repeat) held.repeated = true; };
		const click = () => held.clicks++;
		button.addEventListener('keydown', keydown);
		button.addEventListener('click', click);
		button.addEventListener('keyup', () => {
			button.removeEventListener('keydown', keydown);
			button.removeEventListener('click', click);
			held.released = true;
		}, {once: true});`)
	t.Cleanup(func() { ask(t, `delete window.liveGetMailHeld`) })
	func() {
		defer xdotool(t, "keyup", "Return")
		xdotool(t, "keydown", "Return")
		waitFor(t, "a repeated Enter keydown on Get Mail", func() bool {
			return ask(t, `return liveGetMailHeld.repeated`) == "true"
		})
	}()
	waitFor(t, "Enter key release on Get Mail", func() bool {
		return ask(t, `return liveGetMailHeld.released`) == "true"
	})
	if got := ask(t, `return liveGetMailHeld.clicks`); got != "1" {
		t.Fatalf("holding Enter clicked Get Mail %s times; want 1", got)
	}
	wantCheck("Enter", 2)
	last := time.Date(2026, 12, 30, 15, 47, 0, 0, time.UTC)
	publish(api.SyncPhaseIdle, &last)
	waitFor(t, "the successful check in the live tooltip", func() bool {
		return ask(t, fmt.Sprintf(`const last = new Intl.DateTimeFormat(undefined, {dateStyle:'long',timeStyle:'short'}).format(new Date(%q));
			return liveGetMail.title === 'Get Mail (Ctrl+Shift+N) · Last synced ' + last`, last.Format(time.RFC3339))) == "true"
	})
	if got := ask(t, `return document.activeElement === liveGetMail && !liveGetMail.hasAttribute('aria-describedby')`); got != "true" {
		t.Fatalf("Get Mail lost focus or still reports progress after the check: %s", got)
	}
	if got := rpc.calls.Load(); got != 2 {
		t.Fatalf("one Space press and one held Enter made %d sync.now calls; want 2", got)
	}
}
