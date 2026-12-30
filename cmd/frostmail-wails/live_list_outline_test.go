//go:build integration && linux

package main

import (
	json "encoding/json/v2"
	"fmt"
	"os"
	"reflect"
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

const liveSortButton = `[...document.querySelectorAll('button[aria-haspopup="menu"]')].find(b=>b.textContent.startsWith('Sort by '))`

func liveListSorter(t *testing.T, click func(string)) func(...string) {
	t.Helper()
	// The Wails test binary qualifies the bound method with its package
	// path. Fix only that name, so GTK serves the real sort menu.
	ask(t, fmt.Sprintf(`
		const fetch = window.fetch;
		window.restoreLiveSortFetch = () => { window.fetch = fetch; };
		window.fetch = (url, options) => {
			if (new URL(url, location.href).pathname === '/wails/runtime' &&
				typeof options?.body === 'string' && options.body.includes('"main.Shell.ContextMenu"')) {
				options = {...options, body: options.body.replace('"main.Shell.ContextMenu"', JSON.stringify(%q))};
			}
			return fetch(url, options);
		};`, reflect.TypeFor[Shell]().PkgPath()+".Shell.ContextMenu"))
	t.Cleanup(func() { ask(t, `window.restoreLiveSortFetch(); delete window.restoreLiveSortFetch`) })
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	return func(keys ...string) {
		click(liveSortButton)
		waitFor(t, "the native sort menu", func() bool { return liveMenuOpen(w) })
		xdotool(t, append([]string{"key"}, keys...)...)
		waitFor(t, "the native sort menu to close", func() bool {
			return !liveMenuOpen(w) && ask(t, `return (`+liveSortButton+`)?.ariaExpanded`) == `"false"`
		})
	}
}

func TestMessageListOutlineFollowsChoice(t *testing.T) {
	ready(t)
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &mailsync.Config{
		PollInterval: time.Hour, IdleMax: time.Hour, NoPrefetch: true,
	}})
	mem := imapxtest.StartMemFull(t)
	smtp := smtpxtest.Start(t, imapxtest.Password)
	ctx := t.Context()
	mail := srv.Dial(t)
	const address = "list-outline@mailtest.test"
	day := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	appendMail := func(subject string, hours int) {
		date := day.Add(time.Duration(hours) * time.Hour)
		raw := fmt.Sprintf("From: Ann <ann@mailtest.test>\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nMessage-ID: <%s@mailtest.test>\r\n\r\nBody of %s.\r\n",
			address, date.Format(time.RFC1123Z), subject, subject, subject)
		if _, err := mem.User.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: date, Flags: []imap.Flag{imap.FlagSeen}}); err != nil {
			t.Fatal(err)
		}
	}
	for i, subject := range []string{"Fir", "Elm", "Dune", "Birch", "Alder", "Cedar"} {
		appendMail(subject, i)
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
	if err := mail.Sync().Now(ctx, &api.SyncNowParams{AccountID: account.ID}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fixture's six messages to sync", func() bool {
		ids, err := srv.DB.ViewIDs(ctx, store.ViewFilter{AccountID: account.ID, Role: string(api.MailboxRoleInbox)})
		return err == nil && len(ids) == 6
	})
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	const list = `document.querySelector('[role="listbox"][aria-label="Messages"]')`
	const options = `const list=` + list + `;
		const rows=[...(list?.querySelectorAll('[data-message-id]') ?? [])];
		const subject = row => row.querySelector('.text-list-subject').textContent;`
	wantRows := func(subjects ...string) {
		t.Helper()
		want, _ := json.Marshal(subjects)
		var got string
		defer func() {
			if got != string(want) {
				t.Logf("last visible rows: %s; page: %s", got, ask(t, `return document.body.innerText.slice(0,400)`))
			}
		}()
		waitFor(t, "list order "+string(want), func() bool {
			got = ask(t, options+`return rows.map(subject)`)
			return got == string(want)
		})
	}
	wantRows("Cedar", "Alder", "Birch", "Dune", "Elm", "Fir")

	// Actual pointer and keyboard input matters to WebKit's focus modality.
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^Frostmail$"))[0]
	xdotool(t, "windowactivate", "--sync", wid)
	click := func(expression string) {
		t.Helper()
		point := ask(t, options+`const box=(`+expression+`)?.getBoundingClientRect();
			return box ? [Math.round(box.left + 20), Math.round(box.top + 12)] : null;`)
		var x, y int
		if _, err := fmt.Sscanf(point, "[%d,%d]", &x, &y); err != nil {
			t.Fatalf("click %s at %s: %v", expression, point, err)
		}
		xdotool(t, "mousemove", "--window", wid, strconv.Itoa(x), strconv.Itoa(y), "click", "1")
	}
	clickRow := func(name string) {
		t.Helper()
		click(`rows.find(r=>subject(r)===` + strconv.Quote(name) + `)`)
	}
	openState := options + `return [rows.filter(r=>r.getAttribute('aria-selected')==='true').map(subject),
		[...document.querySelectorAll('section[aria-label="Message"] article')].map(a=>a.getAttribute('aria-label'))]`
	wantOpen := func(name string) {
		t.Helper()
		waitFor(t, name+" selected and open", func() bool {
			return ask(t, openState) == fmt.Sprintf(`[[%q],[%q]]`, name, name)
		})
	}
	const outlineState = options + `return rows.filter(row=>{
		const css=getComputedStyle(row); return css.outlineStyle!=='none' && parseFloat(css.outlineWidth)>0;
	}).map(subject)`
	wantOutline := func(action, name string) {
		t.Helper()
		wantOpen(name)
		// Native menus give focus back to WebKit as they close. Wait through
		// two frames for the window to render the resulting focus change.
		if got, want := ask(t, `await new Promise(requestAnimationFrame); await new Promise(requestAnimationFrame);`+outlineState), fmt.Sprintf(`[%q]`, name); got != want {
			focus := ask(t, options+`const focused = document.activeElement;
				return {element: focused?.tagName, label: focused?.getAttribute('aria-label') ?? focused?.textContent.slice(0,40),
					windowFocused: document.hasFocus(), visible: list?.matches(':focus-visible'), descendant: list?.getAttribute('aria-activedescendant')};`)
			t.Errorf("%s: outlined rows %s, want %s (selected and open); focus: %s", action, got, want, focus)
		} else {
			t.Logf("%s: %s alone outlined, selected and open", action, name)
		}
	}
	rowID := func(name string) int64 {
		t.Helper()
		got := ask(t, options+`return Number(rows.find(r=>subject(r)===`+strconv.Quote(name)+`)?.dataset.messageId)`)
		id, err := strconv.ParseInt(got, 10, 64)
		if err != nil || id <= 0 {
			t.Fatalf("%s ID: %s", name, got)
		}
		return id
	}
	var deleted []int64
	deleteOnly := func(name string, remaining ...string) {
		t.Helper()
		deleted = append(deleted, rowID(name))
		xdotool(t, "key", "Delete")
		wantRows(remaining...)
		role := api.MailboxRoleTrash
		trash, err := mail.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{Role: &role}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = mail.View().Close(ctx, &api.ViewCloseParams{ID: trash.ID}) }()
		rows, err := mail.View().Range(ctx, &api.ViewRangeParams{ID: trash.ID, End: 7})
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		slices.Sort(ids)
		slices.Sort(deleted)
		if !slices.Equal(ids, deleted) {
			t.Fatalf("Delete of %s: Trash IDs = %v; want %v", name, ids, deleted)
		}
		t.Logf("Delete moved only %s", name)
	}

	// Shift+Down still extends the selection without opening either row.
	clickRow("Cedar")
	wantOpen("Cedar")
	xdotool(t, "key", "shift+Down")
	waitFor(t, "two selected messages, no open message", func() bool {
		return ask(t, openState) == `[["Cedar","Alder"],[]]`
	})

	clickRow("Cedar")
	wantOpen("Cedar")
	xdotool(t, "key", "Down")
	wantOutline("before changing sort", "Alder")
	chooseSort := liveListSorter(t, click)
	chooseSort("Home", "Down", "Down", "Down", "Return") // Subject is fourth.
	wantRows("Alder", "Birch", "Cedar", "Dune", "Elm", "Fir")
	wantOutline("after choosing Subject order", "Alder")
	deleteOnly("Alder", "Birch", "Cedar", "Dune", "Elm", "Fir")

	clickRow("Cedar")
	wantOpen("Cedar")
	xdotool(t, "key", "Home")
	wantOutline("Home after clicking Cedar", "Birch")
	deleteOnly("Birch", "Cedar", "Dune", "Elm", "Fir")

	clickRow("Cedar")
	wantOpen("Cedar")
	xdotool(t, "key", "End")
	wantOutline("End after clicking Cedar", "Fir")
	deleteOnly("Fir", "Cedar", "Dune", "Elm")

	clickRow("Elm")
	wantOpen("Elm")
	deleteOnly("Elm", "Cedar", "Dune")
	wantOutline("after deleting the clicked bottom row", "Dune")
	deleteOnly("Dune", "Cedar")

	// When the reader had the pane's keys, sorting must not hand them to
	// the list. Put the sort back to Date for the next test, too.
	wantOpen("Cedar")
	xdotool(t, "key", "Tab")
	waitFor(t, "the reader to have focus", func() bool {
		return ask(t, `return document.activeElement.matches('section[aria-label="Message"]')`) == "true"
	})
	chooseSort("Home", "Return")
	if got := ask(t, `return document.activeElement === (`+liveSortButton+`)`); got != "true" {
		t.Errorf("sort did not leave focus on its button after coming from the reader: %s", got)
	}
}

func TestSortClosesUnloadedMessageBeforeDelete(t *testing.T) {
	testSortBeforeDelete(t, false)
}

func TestSortClearsUnloadedMultiSelectionBeforeDelete(t *testing.T) {
	testSortBeforeDelete(t, true)
}

func testSortBeforeDelete(t *testing.T, multiple bool) {
	t.Helper()
	ready(t)
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &mailsync.Config{
		PollInterval: time.Hour, IdleMax: time.Hour, NoPrefetch: true,
	}})
	mem := imapxtest.StartMemFull(t)
	smtp := smtpxtest.Start(t, imapxtest.Password)
	ctx := t.Context()
	mail := srv.Dial(t)
	const address = "list-sort@mailtest.test"
	day := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= 150; i++ {
		date := day.Add(time.Duration(i) * time.Minute)
		raw := fmt.Sprintf("From: Ann <ann@mailtest.test>\r\nTo: %s\r\nDate: %s\r\nSubject: Message %03d\r\nMessage-ID: <%03d@%s>\r\n\r\nTest message.\r\n",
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
	waitFor(t, "150 messages in the Inbox", func() bool {
		ids, err := srv.DB.ViewIDs(ctx, store.ViewFilter{AccountID: account.ID, Role: string(api.MailboxRoleInbox)})
		return err == nil && len(ids) == 150
	})
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	const dom = `const list=document.querySelector('[aria-label="Messages"][role="listbox"]');
		const rows=[...(list?.querySelectorAll('[data-message-id]') ?? [])];
		const subject = row => row?.querySelector('.text-list-subject')?.textContent;`
	wantFirst := func(name string) {
		t.Helper()
		waitFor(t, name+" at the top of the list", func() bool {
			return ask(t, dom+`return subject(rows[0])`) == strconv.Quote(name)
		})
	}
	wantFirst("Message 150")
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^Frostmail$"))[0]
	xdotool(t, "windowactivate", "--sync", wid)
	clickRow := func(expression string, extend bool) {
		t.Helper()
		point := ask(t, dom+`const r=(`+expression+`).getBoundingClientRect();
			return [Math.round(r.left+20), Math.round(r.top+12)]`)
		var x, y int
		if _, err := fmt.Sscanf(point, "[%d,%d]", &x, &y); err != nil {
			t.Fatalf("click %s at %s: %v", expression, point, err)
		}
		args := []string{"mousemove", "--window", wid, strconv.Itoa(x), strconv.Itoa(y)}
		if extend {
			args = append(args, "keydown", "ctrl", "click", "1", "keyup", "ctrl")
		} else {
			args = append(args, "click", "1")
		}
		xdotool(t, args...)
	}
	click := func(expression string) { clickRow(expression, false) }
	reader := func() string {
		return ask(t, dom+`return [rows.filter(r=>r.ariaSelected==='true').map(subject),
			document.querySelector('section[aria-label="Message"] article')?.ariaLabel ?? null]`)
	}
	click(`rows[0]`)
	waitFor(t, "Message 150 selected and open", func() bool { return reader() == `[["Message 150"],"Message 150"]` })
	if multiple {
		clickRow(`rows.find(row=>subject(row)==='Message 148')`, true)
		waitFor(t, "only Messages 150 and 148 selected", func() bool { return reader() == `[["Message 150","Message 148"],null]` })
	}
	trash := func() []string {
		t.Helper()
		role := api.MailboxRoleTrash
		v, err := mail.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{Role: &role}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = mail.View().Close(ctx, &api.ViewCloseParams{ID: v.ID}) }()
		if v.Count == 0 {
			return nil
		}
		rows, err := mail.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, End: v.Count})
		if err != nil {
			t.Fatal(err)
		}
		subjects := make([]string, 0, len(rows))
		for _, row := range rows {
			subjects = append(subjects, row.Subject)
		}
		return subjects
	}
	if before := trash(); len(before) != 0 {
		t.Fatalf("initial Trash = %v, want empty", before)
	}
	chooseSort := liveListSorter(t, click)
	chooseSort("Home", "Down", "Down", "Down", "Return") // Subject, ascending.
	wantFirst("Message 001")
	if !multiple {
		waitFor(t, "the list to take Delete after sort", func() bool {
			return ask(t, dom+`return document.activeElement===list`) == "true"
		})
	}
	beforeDelete := reader()
	xdotool(t, "key", "Delete")
	afterKey := trash()

	// Ask to delete another row deliberately. Mail actions run in order, so
	// seeing this one in Trash also checks the earlier key did not move 001.
	click(`rows.find(row=>subject(row)==='Message 002')`)
	waitFor(t, "Message 002 selected and open", func() bool { return reader() == `[["Message 002"],"Message 002"]` })
	xdotool(t, "key", "Delete")
	var subjects []string
	waitFor(t, "explicitly chosen Message 002 in Trash", func() bool {
		subjects = trash()
		return slices.Contains(subjects, "Message 002")
	})
	t.Logf("Trash: 0 before sort; %d after first Delete; %d after explicit Delete: %v", len(afterKey), len(subjects), subjects)
	if len(afterKey) != 0 {
		t.Errorf("Trash after sorting and pressing Delete = %v, want empty", afterKey)
	}
	chooseSort("Home", "Return") // Restore Date for the next live test.
	wantFirst("Message 150")
	if !slices.Equal(subjects, []string{"Message 002"}) {
		t.Errorf("Trash = %v, want only explicitly chosen Message 002", subjects)
	}
	if beforeDelete != `[[],null]` {
		t.Errorf("after sorting, [selection, reader] = %s, want [[],null]", beforeDelete)
	}
}
