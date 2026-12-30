//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestMailToolbarKeysActOnce(t *testing.T) {
	ready(t)
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &mailsync.Config{
		PollInterval: time.Hour, IdleMax: time.Hour, NoPrefetch: true,
	}})
	mem := imapxtest.StartMemFull(t)
	smtp := smtpxtest.Start(t, imapxtest.Password)
	ctx := t.Context()
	mail := srv.Dial(t)
	const address = "toolbar-keys@mailtest.test"
	day := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= 15; i++ {
		date := day.Add(time.Duration(i) * time.Minute)
		raw := fmt.Sprintf("From: Ann <ann@mailtest.test>\r\nTo: %s\r\nDate: %s\r\nSubject: Message %02d\r\nMessage-ID: <%02d@%s>\r\n\r\nTest message.\r\n",
			address, date.Format(time.RFC1123Z), i, i, address)
		if _, err := mem.User.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: date, Flags: []imap.Flag{imap.FlagSeen}}); err != nil {
			t.Fatal(err)
		}
	}
	o := mem.DialOptions()
	account, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: address, Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username},
		SMTP: smtp.Config(o.Username),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mail.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: account.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	ids := func(role string) []int64 {
		t.Helper()
		rows, err := srv.DB.ViewIDs(ctx, store.ViewFilter{AccountID: account.ID, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	waitFor(t, "15 messages in the Inbox", func() bool { return len(ids("inbox")) == 15 })
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	width, height := w.Size()
	t.Cleanup(func() { w.SetSize(width, height) })
	w.SetSize(1260, 780)
	bindLiveToolbarMenu(t)
	const dom = `const box = document.querySelector('[data-message-actions]');
		const button = name => box?.querySelector('button[aria-label="' + name + '"]');
		const rows = [...document.querySelectorAll('[role="option"][data-message-id]')];
		const selected = rows.filter(row => row.ariaSelected === 'true');
		const article = document.querySelector('section[aria-label="Message"] article');`
	waitFor(t, "visible list and Move button at wide size", func() bool {
		return ask(t, dom+`return !!rows[0] && !!button('Move')`) == "true"
	})
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^Frostmail$"))[0]
	xdotool(t, "windowactivate", "--sync", wid)
	click := func(expr string) {
		t.Helper()
		point := ask(t, dom+`const r=(`+expr+`).getBoundingClientRect(); return [Math.round(r.left+r.width/2), Math.round(r.top+r.height/2)];`)
		var x, y int
		if _, err := fmt.Sscanf(point, "[%d,%d]", &x, &y); err != nil {
			t.Fatalf("click %s: %s", expr, point)
		}
		xdotool(t, "mousemove", "--window", wid, strconv.Itoa(x), strconv.Itoa(y), "click", "1")
		xdotool(t, "mousemove", "--window", wid, "5", "460") // do not hover a GTK menu row
	}
	press := func(keys ...string) { xdotool(t, append([]string{"key"}, keys...)...) }
	wantFocus := func(expr string) {
		t.Helper()
		if got := ask(t, dom+`return [document.activeElement === (`+expr+`), document.activeElement.outerHTML.slice(0,250)];`); !strings.HasPrefix(got, "[true,") {
			t.Fatalf("focus should be %s, got %s", expr, got)
		}
	}
	openID := func() int64 {
		t.Helper()
		const opened = `selected.length === 1 && selected[0].querySelector('.text-list-subject').textContent === article?.ariaLabel`
		waitFor(t, "one selected row matching the reader", func() bool { return ask(t, dom+`return `+opened) == "true" })
		got := ask(t, dom+`return Number(selected[0].dataset.messageId)`)
		id, err := strconv.ParseInt(got, 10, 64)
		if err != nil || id <= 0 {
			t.Fatalf("open message ID: %s", got)
		}
		return id
	}
	// A live count follows a specific message, not just a toolbar re-render.
	counts := func(step string, inbox, trash, archive int) {
		t.Helper()
		want := [3]int{inbox, trash, archive}
		got := [3]int{len(ids("inbox")), len(ids("trash")), len(ids("archive"))}
		t.Logf("%s: inbox/trash/archive = %v", step, got)
		if got != want {
			t.Fatalf("want inbox/trash/archive %v, got %v", want, got)
		}
	}
	moved := func(id int64, inbox int, dest string) {
		t.Helper()
		waitFor(t, fmt.Sprintf("message %d in %s and %d messages in Inbox", id, dest, inbox), func() bool {
			return len(ids("inbox")) == inbox && slices.Contains(ids(dest), id)
		})
		wantFocus("box")
	}
	// Observe a real autorepeat event before releasing the physical key.
	ask(t, `const controller = new AbortController(); window.toolbarKeysProbe = controller;
		window.toolbarRepeat = ''; window.toolbarPageKeys = [];
		window.addEventListener('keydown', e => {
			if (e.repeat) window.toolbarRepeat = e.key;
			window.toolbarPageKeys.push(e.key);
		}, {capture:true, signal: controller.signal});`)
	defer func() {
		xdotool(t, "keyup", "space", "Return", "Delete")
		ask(t, `window.toolbarKeysProbe.abort(); delete window.toolbarKeysProbe; delete window.toolbarRepeat; delete window.toolbarPageKeys;`)
	}()
	hold := func(xKey, domKey string) {
		t.Helper()
		ask(t, `window.toolbarRepeat = '';`)
		xdotool(t, "keydown", xKey)
		waitFor(t, "autorepeat of "+xKey, func() bool { return ask(t, `return window.toolbarRepeat`) == strconv.Quote(domKey) })
	}
	const getMail = `document.querySelector('[role="toolbar"] button[aria-label="Get Mail"]')`
	click(getMail)
	wantFocus(getMail)
	press("ctrl+alt+f")
	wantFocus(`document.querySelector('input[aria-label="Search"]')`)
	t.Log("Ctrl+Alt+F moved focus from the clicked Get Mail button to Search")

	const reader = `document.querySelector('section[aria-label="Message"]')`
	click("rows[0]")
	first := openID()
	counts("before keyboard input", 15, 0, 0)
	press("Tab")
	wantFocus(reader)
	press("Tab")
	wantFocus("button('Delete')")
	press("Right")
	wantFocus("button('Archive')")
	press("shift+Tab")
	wantFocus("button('Delete')")
	press("ctrl+a", "Delete")
	if got := openID(); got != first {
		t.Fatalf("toolbar keys changed the selection from %d to %d", first, got)
	}
	counts("Ctrl+A and Delete on a button", 15, 0, 0)
	press("Escape")
	wantFocus(reader)
	press("Tab")
	wantFocus("button('Delete')")
	hold("space", " ")
	counts("held Space before release", 15, 0, 0)
	xdotool(t, "keyup", "space")
	moved(first, 14, "trash")
	press("space", "Return", "space", "Return")
	counts("Space release, then fresh Space and Enter", 14, 1, 0)

	second := openID()
	press("Right", "Right")
	wantFocus("button('Archive')")
	hold("Return", "Enter")
	counts("held Enter before release", 14, 1, 0)
	xdotool(t, "keyup", "Return")
	moved(second, 13, "archive")
	press("space", "Return", "space", "Return")
	counts("Enter release, then fresh Space and Enter", 13, 1, 1)

	third := openID()
	press("Left")
	wantFocus("button('Move')")
	press("Return")
	waitFor(t, "native Move menu", func() bool { return liveMenuOpen(w) })
	ask(t, `window.toolbarPageKeys = [];`)
	press("ctrl+a", "End", "Delete", "Escape")
	waitFor(t, "native Move menu to close", func() bool {
		return !liveMenuOpen(w) && ask(t, dom+`return button('Move').ariaExpanded`) == `"false"`
	})
	if got := ask(t, `return window.toolbarPageKeys`); got != "[]" {
		t.Fatalf("native Move menu leaked keys to the page: %s", got)
	}
	counts("Ctrl+A, End, Delete and Escape in Move", 13, 1, 1)
	wantFocus("box")
	press("Left", "Return")
	waitFor(t, "native Move menu to reopen", func() bool { return liveMenuOpen(w) })
	press("Down", "Down", "Down", "Return")
	waitFor(t, "Move to close", func() bool { return !liveMenuOpen(w) })
	waitFor(t, "the moved message to leave Inbox", func() bool { return len(ids("inbox")) == 12 })
	if slices.Contains(ids("inbox"), third) {
		t.Fatalf("Move did not move the open message %d", third)
	}
	wantFocus("box")
	press("space", "Return", "space", "Return")
	counts("Move, then fresh Space and Enter", 12, 1, 1)

	fourth := openID()
	click("button('Delete')")
	moved(fourth, 11, "trash")
	press("space", "Return", "space", "Return")
	counts("pointer Delete, then fresh Space and Enter", 11, 2, 1)
	next := openID()
	hold("Delete", "Delete")
	xdotool(t, "keyup", "Delete")
	press("ctrl+alt+a")
	if got := openID(); got != next {
		t.Fatalf("Delete or Archive from the actions group changed the selection from %d to %d", next, got)
	}
	counts("held Delete and Ctrl+Alt+A after pointer Delete", 11, 2, 1)
	waitFor(t, "Undo for the pointer Delete", func() bool {
		return ask(t, `return [...document.querySelectorAll('button')].some(b => b.textContent === 'Undo')`) == "true"
	})
	wantFocus("box")
	press("ctrl+z")
	waitFor(t, "Ctrl+Z to restore the pointer-deleted message", func() bool {
		return slices.Contains(ids("inbox"), fourth) && !slices.Contains(ids("trash"), fourth)
	})
	counts("Ctrl+Z from the actions group", 12, 1, 1)

	w.SetSize(mainMinWidth, mainMinHeight)
	waitFor(t, "overflow button", func() bool { return ask(t, dom+`return !!button('More Toolbar Items')`) == "true" })
	press("Left")
	wantFocus("button('More Toolbar Items')")
	press("space")
	waitFor(t, "native overflow menu", func() bool { return liveMenuOpen(w) })
	ask(t, `window.toolbarPageKeys = [];`)
	press("ctrl+a", "Delete", "Escape")
	waitFor(t, "native overflow menu to close", func() bool {
		return !liveMenuOpen(w) && ask(t, dom+`return button('More Toolbar Items').ariaExpanded`) == `"false"`
	})
	if got := ask(t, `return window.toolbarPageKeys`); got != "[]" {
		t.Fatalf("native overflow menu leaked keys to the page: %s", got)
	}
	counts("Ctrl+A, Delete and Escape in overflow", 12, 1, 1)
}
