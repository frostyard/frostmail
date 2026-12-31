//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestRepeatingTaskRescheduleRefusalInWindow(t *testing.T) {
	ready(t)
	srv := rpctest.Start(t)
	ctx := t.Context()
	const raw = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTODO\r\nUID:weekly\r\nSUMMARY:Weekly task\r\n" +
		"DTSTART;VALUE=DATE:20000109\r\nDUE;VALUE=DATE:20000111\r\nRRULE:FREQ=WEEKLY\r\nEND:VTODO\r\nEND:VCALENDAR\r\n"
	var id int64
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		server := store.ServerConfig{Host: "mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: "me"}
		account, err := tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP,
			Email: "me@mailtest.test", Auth: api.AuthKindPassword, IMAP: server, SMTP: server})
		if err != nil {
			return err
		}
		if err := tx.SetService(ctx, account.ID, api.ServiceKindTasks, true, "https://tasks.example/"); err != nil {
			return err
		}
		cols, err := tx.ReplaceCollections(ctx, account.ID, api.CollectionKindTasklist, []store.RemoteCollection{{Href: "/tasks/", Name: "Home"}})
		if err != nil {
			return err
		}
		id, err = tx.PutObject(ctx, store.Object{CollectionID: cols[0].ID, Kind: store.ObjectVTodo,
			UID: "weekly", Href: "/tasks/weekly.ics", Raw: []byte(raw), ETag: `"original"`})
		if err != nil {
			return err
		}
		return tx.IndexTask(ctx, id, store.TaskRow{UID: "weekly", Title: "Weekly task", Due: "2000-01-11"})
	}); err != nil {
		t.Fatal(err)
	}
	mail := srv.Dial(t)
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(socket)
		ask(t, `document.querySelector('[aria-label="Modules"] button[aria-label="Mail"]')?.click()`)
	})
	const tasks = `document.querySelector('[aria-label="Modules"] button[aria-label="Tasks"]')`
	waitFor(t, "the Tasks module button", func() bool { return ask(t, `return !!`+tasks) == "true" })
	ask(t, tasks+`.click()`)
	row := fmt.Sprintf(`document.querySelector('[role="option"][data-id="%d"]')`, id)
	waitFor(t, "the weekly task row", func() bool { return ask(t, `return !!`+row) == "true" })
	ask(t, row+`.click()`)
	const due = `document.querySelector('input[aria-label="Due"]')`
	waitFor(t, "the saved due date", func() bool { return ask(t, `return `+due+`?.value`) == `"2000-01-11"` })
	choose := func(day string) {
		// Set the DOM value the way the picker does, without going through
		// React's JavaScript value tracker before the change event.
		ask(t, fmt.Sprintf(`const due = %s;
			Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(due, %q);
			due.dispatchEvent(new Event('change', {bubbles: true}));`, due, day))
	}
	choose("2000-01-08")
	const discard = `[...document.querySelectorAll('[role="alert"] button')].find(b => b.textContent.trim() === 'Discard My Change')`
	const reason = `Not saved: choose a later due date so the repeating task can keep its start date.`
	waitFor(t, "the reschedule refusal", func() bool {
		return ask(t, `return !!`+discard+` || `+due+`?.value === '2000-01-11'`) == "true"
	})
	if got := ask(t, `return `+discard+`?.parentElement.textContent.replace('Discard My Change', '').trim()`); got != fmt.Sprintf("%q", reason) {
		t.Fatalf("reschedule warning = %s; want %q", got, reason)
	}
	if got := ask(t, `return `+due+`.value`); got != `"2000-01-08"` {
		t.Errorf("refused draft = %s; want the chosen date", got)
	}
	ask(t, discard+`.click()`)
	waitFor(t, "Discard My Change restores the saved date", func() bool {
		return ask(t, `return !`+discard+` && `+due+`?.value === '2000-01-11'`) == "true"
	})
	// The same picker can save a date that does not move the start.
	choose("2000-01-12")
	waitFor(t, "the later date saved in maild", func() bool {
		task, err := mail.Tasks().Get(ctx, &api.TasksGetParams{ID: id})
		return err == nil && task.Due == "2000-01-12"
	})
}
