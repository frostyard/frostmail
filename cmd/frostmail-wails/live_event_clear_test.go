//go:build integration && linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestEventDateSegmentTyping(t *testing.T) {
	ready(t)
	srv := rpctest.Start(t)
	ctx := t.Context()
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		server := store.ServerConfig{Host: "mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: "me"}
		account, err := tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP,
			Email: "me@mailtest.test", Auth: api.AuthKindPassword, IMAP: server, SMTP: server})
		if err != nil {
			return err
		}
		if err := tx.SetService(ctx, account.ID, api.ServiceKindCalendar, true, "https://calendar.example/"); err != nil {
			return err
		}
		_, err = tx.ReplaceCollections(ctx, account.ID, api.CollectionKindCalendar,
			[]store.RemoteCollection{{Href: "/calendar/", Name: "Work"}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	target := json.RawMessage(`{"kind":"new","allDay":false,"start":"2026-10-15T09:00:00.000Z","end":"2026-10-15T10:30:00.000Z","startDate":"","endDate":""}`)
	if err := live.host.openEvent("event-new-clear", target, "New Event"); err != nil {
		t.Fatal(err)
	}
	w, ok := live.host.window("event-new-clear")
	if !ok {
		t.Fatal("no event window")
	}
	t.Cleanup(func() { w.Close() })
	const start = `document.querySelector('input[aria-label="Start date"]')`
	const end = `document.querySelector('input[aria-label="End date"]')`
	waitFor(t, "the new event editor", func() bool {
		return w.IsVisible() && askIn(t, w, `return `+start+`?.value`) == `"2026-10-15"`
	})
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^New Event$"))[0]
	xdotool(t, "windowactivate", "--sync", wid)
	askIn(t, w, start+`.focus(); return true`)
	xdotool(t, "key", "Right", "Right")
	for _, step := range []struct{ key, value string }{{"2", "0002-10-15"}, {"0", "0020-10-15"}, {"2", "0202-10-15"}} {
		xdotool(t, "key", step.key)
		waitFor(t, "the interim year "+step.value, func() bool {
			return askIn(t, w, `return `+start+`?.value`) == fmt.Sprintf("%q", step.value)
		})
		if got := askIn(t, w, `return `+end+`.value`); got != `"2026-10-15"` {
			t.Fatalf("the interim year %s moved the end to %s", step.value, got)
		}
	}
	xdotool(t, "key", "7")
	waitFor(t, "the completed year", func() bool {
		return askIn(t, w, `return `+start+`?.value`) == `"2027-10-15"` &&
			askIn(t, w, `return `+end+`?.value`) == `"2027-10-15"`
	})
}
