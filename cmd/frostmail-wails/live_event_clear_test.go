//go:build integration && linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestEventStartSegmentTyping(t *testing.T) {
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
	target := json.RawMessage(`{"kind":"new","allDay":false,"start":"2026-10-15T17:00:00.000Z","end":"2026-10-15T18:30:00.000Z","startDate":"","endDate":""}`)
	if err := live.host.openEvent("event-new-clear", target, "New Event"); err != nil {
		t.Fatal(err)
	}
	w, ok := live.host.window("event-new-clear")
	if !ok {
		t.Fatal("no event window")
	}
	t.Cleanup(func() {
		live.app.Event.EmitEvent(&application.CustomEvent{Name: eventEventCloseState, Sender: w.Name(), Data: "finish"})
		waitFor(t, "the event editor to close", func() bool {
			_, open := live.app.Window.GetByName(w.Name())
			return !open
		})
	})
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

	const startTime = `document.querySelector('input[aria-label="Start time"]')`
	const endTime = `document.querySelector('input[aria-label="End time"]')`
	askIn(t, w, startTime+`.focus(); return true`)
	xdotool(t, "key", "1")
	var hour string
	waitFor(t, "the interim hour", func() bool {
		hour = askIn(t, w, `return `+startTime+`.value`)
		return hour == `"13:00"` || hour == `"01:00"`
	})
	if got := askIn(t, w, `return `+endTime+`.value`); got != `"18:30"` {
		t.Fatalf("the interim hour %s moved the end to %s", hour, got)
	}
	wantStart, wantEnd, wantEndDate := `"11:00"`, `"12:30"`, `"2027-10-15"`
	if hour == `"13:00"` {
		wantStart, wantEnd, wantEndDate = `"23:00"`, `"00:30"`, `"2027-10-16"`
	}
	xdotool(t, "key", "1")
	waitFor(t, "the completed hour and its 90-minute duration", func() bool {
		return askIn(t, w, `return `+startTime+`.value`) == wantStart &&
			askIn(t, w, `return `+endTime+`.value`) == wantEnd && askIn(t, w, `return `+end+`.value`) == wantEndDate
	})
}
