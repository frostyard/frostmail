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

func TestMailToolbarKeysActOnce(t *testing.T) { checkMailToolbarKeys(t, false) }

func TestMailToolbarPointerKeys(t *testing.T) { checkMailToolbarKeys(t, true) }

func checkMailToolbarKeys(t *testing.T, pointer bool) {
	ready(t)
	var checks getMailSyncRPC
	srv := rpctest.StartWith(t, rpctest.Options{
		Sync: &mailsync.Config{PollInterval: time.Hour, IdleMax: time.Hour, NoPrefetch: true},
		Services: func(s *api.Services) {
			if pointer {
				// Observe the explicit Get Mail requests, not sync completion,
				// which also changes during setup and can coalesce requests.
				checks.SyncService = s.Sync
				s.Sync = &checks
			}
		},
	})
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
		const button = name => (box ?? document.querySelector('[aria-label="Toolbar"]'))?.querySelector('button[aria-label="' + name + '"]');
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
		waitFor(t, "focus on "+expr, func() bool {
			return ask(t, dom+`return document.activeElement === (`+expr+`)`) == "true"
		})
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
	}
	// Observe a real autorepeat event before releasing the physical key.
	ask(t, `const controller = new AbortController(); window.toolbarKeysProbe = controller;
		window.toolbarRepeat = ''; window.toolbarPageKeys = [];
		window.addEventListener('keydown', e => {
			if (e.repeat) window.toolbarRepeat = e.key;
			window.toolbarPageKeys.push(e.key);
		}, {capture:true, signal: controller.signal});`)
	defer func() {
		xdotool(t, "keyup", "space", "Return", "Delete", "a", "alt", "ctrl")
		ask(t, `window.toolbarKeysProbe.abort(); delete window.toolbarKeysProbe; delete window.toolbarRepeat; delete window.toolbarPageKeys; delete window.toolbarArchiveDefaults;`)
	}()
	hold := func(xKey, domKey string) {
		t.Helper()
		ask(t, `window.toolbarRepeat = '';`)
		xdotool(t, "keydown", xKey)
		waitFor(t, "autorepeat of "+xKey, func() bool { return ask(t, `return window.toolbarRepeat`) == strconv.Quote(domKey) })
	}
	const getMail = `document.querySelector('[role="toolbar"] button[aria-label="Get Mail"]')`
	const reader = `document.querySelector('section[aria-label="Message"]')`
	const list = `document.querySelector('[role="listbox"][aria-label="Messages"]')`
	click("rows[0]")
	if pointer {
		const sidebar = `document.querySelector('[role="tree"][aria-label="Mailboxes"]')`
		const todoBar = `document.querySelector('[role="toolbar"] button[aria-label="To-Do Bar"]')`
		const toggleSidebar = `document.querySelector('[role="toolbar"] button[aria-label="Toggle Sidebar"]')`
		wantCheck := func(via string, want int32) {
			t.Helper()
			waitFor(t, "Get Mail via "+via, func() bool { return checks.calls.Load() >= want })
			if got := checks.calls.Load(); got != want {
				t.Fatalf("Get Mail via %s: got %d cumulative sync.now calls; want %d", via, got, want)
			}
			if got := checks.accountID.Load(); got != account.ID {
				t.Fatalf("Get Mail via %s: checked account %d; want %d", via, got, account.ID)
			}
		}
		for _, control := range []struct{ name, expr string }{
			{"Get Mail", getMail}, {"To-Do Bar", todoBar}, {"Toggle Sidebar", toggleSidebar},
		} {
			before := openID()
			next := ask(t, dom+`return Number(rows[rows.indexOf(selected[0])+1].dataset.messageId)`)
			click(control.expr)
			hold("Delete", "Delete")
			xdotool(t, "keyup", "Delete")
			if got := openID(); got != before {
				t.Fatalf("held Delete after %s changed selection from %d to %d", control.name, before, got)
			}
			press("Down")
			waitFor(t, "Down after clicking "+control.name+" to select the next mail", func() bool {
				return ask(t, dom+`return Number(selected[0]?.dataset.messageId)`) == next
			})
			wantFocus(list)
			counts("held Delete after clicking "+control.name, 15, 0, 0)
		}
		var wantChecks int32 = 1
		wantCheck("click", wantChecks)
		if got := ask(t, `return (`+todoBar+`).ariaPressed === 'true' && !(`+sidebar+`)`); got != "true" {
			t.Fatalf("pointer click did not open the To-Do Bar and hide the sidebar: %s", got)
		}
		click(toggleSidebar) // Reopen it for the keyboard cases below.
		waitFor(t, "sidebar restored", func() bool { return ask(t, `return !!(`+sidebar+`)`) == "true" })
		for _, pane := range []string{list, reader, sidebar} {
			for _, key := range []string{"Return", "space"} {
				ask(t, `(`+pane+`).focus(); (`+getMail+`).focus();`)
				press(key)
				wantChecks++
				wantCheck(key, wantChecks)
				wantFocus(getMail)
				ask(t, `(`+pane+`).focus(); (`+todoBar+`).focus();`)
				const todoPressed = `return (` + todoBar + `).ariaPressed`
				var wantPressed string
				switch got := ask(t, todoPressed); got {
				case `"true"`:
					wantPressed = `"false"`
				case `"false"`:
					wantPressed = `"true"`
				default:
					t.Fatalf("To-Do Bar aria-pressed before %s after using %s: %s", key, pane, got)
				}
				press(key)
				waitFor(t, fmt.Sprintf("To-Do Bar to toggle to %s on %s after using %s", wantPressed, key, pane), func() bool {
					return ask(t, todoPressed) == wantPressed
				})
				wantFocus(todoBar)
			}
			t.Logf("Enter and Space requested a mail check and toggled To-Do Bar after %s", pane)
		}
		ask(t, `(`+getMail+`).focus()`)
		press("ctrl+alt+f")
		wantFocus(`document.querySelector('input[aria-label="Search"]')`)
		counts("before pointer message actions", 15, 0, 0)
		downThen := func(key string) {
			t.Helper()
			before := openID()
			press("Down", key)
			if got := openID(); got == before {
				t.Fatalf("Down followed by %s did not advance from %d", key, before)
			}
			wantFocus(list)
		}

		ask(t, `(`+list+`).focus()`)
		archived := openID()
		click("button('Archive')")
		moved(archived, 14, "archive")
		wantFocus(list)
		downThen("space")
		counts("pointer Archive, Down, Space", 14, 0, 1)

		marked := openID()
		seen := false
		if err := mail.Message().SetFlags(ctx, &api.MessageSetFlagsParams{IDs: []int64{marked}, Changes: api.FlagChanges{Seen: &seen}}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "Mark as Read offered", func() bool { return ask(t, dom+`return !!button('Mark as Read')`) == "true" })
		click("button('Mark as Read')")
		waitFor(t, "clicked message marked read", func() bool {
			rows, err := mail.Message().Summaries(ctx, &api.MessageSummariesParams{IDs: []int64{marked}})
			return err == nil && len(rows) == 1 && rows[0].Flags.Seen
		})
		wantFocus(list)
		downThen("Return")
		counts("pointer Mark as Read, Down, Enter", 14, 0, 1)

		deleted := openID()
		click("button('Delete')")
		moved(deleted, 13, "trash")
		wantFocus(list)
		press("space", "Return")
		for _, key := range [][2]string{{"space", " "}, {"Return", "Enter"}, {"Delete", "Delete"}} {
			hold(key[0], key[1])
			xdotool(t, "keyup", key[0])
		}
		counts("pointer Delete, fresh Space and Enter, then held Space, Enter and Delete", 13, 1, 1)
		waitFor(t, "Undo for pointer Delete", func() bool {
			return ask(t, `return document.body.textContent.includes('Moved 1 message to Trash.')`) == "true"
		})
		press("ctrl+z")
		moved(deleted, 14, "inbox")
		counts("Ctrl+Z after pointer Delete", 14, 0, 1)

		moving := openID()
		click("button('Move')")
		waitFor(t, "clicked native Move menu", func() bool { return liveMenuOpen(w) })
		press("Down", "Down", "Down", "Return")
		waitFor(t, "the clicked Move to close and move the message", func() bool {
			return !liveMenuOpen(w) && !slices.Contains(ids("inbox"), moving)
		})
		wantFocus(list)
		downThen("space")
		counts("pointer Move, choose a mailbox, Down, Space", 13, 0, 1)

		ask(t, `(`+reader+`).focus()`)
		click("button('Flag')")
		waitFor(t, "clicked native Flag menu", func() bool { return liveMenuOpen(w) })
		press("Escape")
		waitFor(t, "Flag closed", func() bool {
			return !liveMenuOpen(w) && ask(t, dom+`return button('Flag').ariaExpanded`) == `"false"`
		})
		wantFocus(reader)

		w.SetSize(mainMinWidth, mainMinHeight)
		waitFor(t, "overflow button", func() bool { return ask(t, dom+`return !!button('More Toolbar Items')`) == "true" })
		ask(t, `(`+sidebar+`).focus()`)
		click("button('More Toolbar Items')")
		waitFor(t, "clicked native overflow", func() bool { return liveMenuOpen(w) })
		press("Escape")
		waitFor(t, "overflow closed", func() bool {
			return !liveMenuOpen(w) && ask(t, dom+`return button('More Toolbar Items').ariaExpanded`) == `"false"`
		})
		wantFocus(sidebar)
		return
	}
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
	wantFocus("box")
	press("space", "Return", "space", "Return")
	counts("Space release, then fresh Space and Enter", 14, 1, 0)

	second := openID()
	press("Right")
	wantFocus("button('Delete')")
	press("Right")
	wantFocus("button('Archive')")
	hold("Return", "Enter")
	counts("held Enter before release", 14, 1, 0)
	xdotool(t, "keyup", "Return")
	moved(second, 13, "archive")
	wantFocus("box")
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
	press("Left")
	wantFocus("button('Move')")
	press("Return")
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

	next := openID()
	hold("Delete", "Delete")
	xdotool(t, "keyup", "Delete")
	press("ctrl+alt+a")
	if got := openID(); got != next {
		t.Fatalf("Delete or Archive from the actions group changed the selection from %d to %d", next, got)
	}
	counts("held Delete and Ctrl+Alt+A from the actions group", 12, 1, 1)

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
	wantFocus("box")
	press("ctrl+z")
	moved(third, 13, "inbox")
	counts("Ctrl+Z from the actions group", 13, 1, 1)

	ask(t, `(`+list+`).focus()`)
	archived := openID()
	ask(t, `window.toolbarRepeat = ''; window.toolbarArchiveDefaults = [];
		window.addEventListener('keydown', e => {
			if (e.key === 'a' && e.repeat) setTimeout(() => window.toolbarArchiveDefaults.push(e.defaultPrevented), 0);
		}, {signal: window.toolbarKeysProbe.signal});`)
	xdotool(t, "keydown", "ctrl", "keydown", "alt", "keydown", "a")
	// The held chord is the input under test, not a synchronization wait.
	time.Sleep(2 * time.Second)
	waitFor(t, "autorepeat of the held Archive chord", func() bool {
		return ask(t, `return window.toolbarRepeat`) == `"a"`
	})
	xdotool(t, "keyup", "a", "keyup", "alt", "keyup", "ctrl")
	if got := ask(t, `return window.toolbarArchiveDefaults.length > 0 && window.toolbarArchiveDefaults.every(Boolean)`); got != "true" {
		t.Fatalf("repeated Archive keydowns were not all cancelled: %s", ask(t, `return window.toolbarArchiveDefaults`))
	}
	moved(archived, 12, "archive")
	counts("two-second held Ctrl+Alt+A from the list", 12, 1, 2)

	fresh := openID()
	press("ctrl+alt+a")
	moved(fresh, 11, "archive")
	counts("fresh Ctrl+Alt+A after releasing the held chord", 11, 1, 3)
}
